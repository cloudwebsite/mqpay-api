package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mqpay/api/ent"
	"mqpay/api/ent/apicredential"
	"mqpay/api/ent/merchantnotifyjob"
	"mqpay/api/internal/db"
	"mqpay/api/internal/logger"
	"mqpay/api/internal/pkg/epay"
	"mqpay/api/internal/pkg/secrethash"
	"mqpay/api/internal/pkg/secretbox"
	"mqpay/api/internal/pkg/sign"
	"mqpay/api/internal/snowflake"

	"go.uber.org/fx"
)

// 商户异步通知出站 UA（与监控 App 统一，避免默认 Go-http-client / 自定义 bot 串被拦）。
const notifyHTTPUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36 Edg/159.0.0.0"

type NotifyService struct {
	db     *db.Client
	log    *logger.Logger
	vault  *secretbox.Vault
	client *http.Client
}

func NewNotifyService(db *db.Client, log *logger.Logger, vault *secretbox.Vault) *NotifyService {
	return &NotifyService{
		db:  db,
		log: log,
		vault: vault,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

type NotifyPayload struct {
	OutTradeNo     string `json:"out_trade_no"`
	OrderID        string `json:"order_id"`
	AmountCents    int    `json:"amount_cents"`
	PayAmountCents int    `json:"pay_amount_cents"`
	Channel        string `json:"channel"`
	Status         string `json:"status"`
	SettleType     string `json:"settle_type"`
	PaidAt         int64  `json:"paid_at"`
}

func (s *NotifyService) EnqueueOrderPaid(order *ent.Order) {
	if order == nil || order.NotifyURL == "" || s.db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	payloadBody, style, err := s.buildPayload(ctx, order)
	if err != nil {
		s.log.Warn(ctx, "merchant notify build payload failed", "order_id", order.ID, "err", err)
		return
	}
	id, err := snowflake.NextID()
	if err != nil {
		s.log.Warn(ctx, "merchant notify enqueue id failed", "err", err)
		return
	}
	now := time.Now()
	_, err = s.db.Ent().MerchantNotifyJob.Create().
		SetID(id).
		SetUserID(order.UserID).
		SetOrderID(order.ID).
		SetOutTradeNo(order.OutTradeNo).
		SetNotifyURL(order.NotifyURL).
		SetPayload(payloadBody).
		SetStatus("pending").
		SetAttempts(0).
		SetMaxAttempts(8).
		SetNextRetryAt(now).
		Save(ctx)
	if err != nil {
		s.log.Warn(ctx, "merchant notify enqueue failed", "order_id", order.ID, "err", err)
		return
	}
	s.log.Info(ctx, "merchant notify enqueued", "order_id", order.ID, "style", style)
	go s.processOne(id)
}

func (s *NotifyService) buildPayload(ctx context.Context, order *ent.Order) (body string, style string, err error) {
	style = strings.ToLower(strings.TrimSpace(order.NotifyStyle))
	if style == "" {
		style = epay.NotifyStyleOpen
	}
	if style == epay.NotifyStyleEpay {
		secret, err := s.resolveSecret(ctx, order)
		if err != nil {
			return "", style, err
		}
		q := epay.BuildNotifyQuery(epay.NotifyParams{
			PID:         order.AccessKey,
			Type:        epay.ChannelToTypeName(order.Channel),
			OutTradeNo:  order.OutTradeNo,
			TradeNo:     epay.FormatTradeNo(order.ID),
			Money:       epay.FenToYuan(order.AmountCents),
			ReallyMoney: epay.FenToYuan(order.PayAmountCents),
			Name:        order.ProductName,
			Sitename:    order.Sitename,
			Param:       order.Param,
		}, secret)
		return q, style, nil
	}
	payload := NotifyPayload{
		OutTradeNo:     order.OutTradeNo,
		OrderID:        fmt.Sprintf("%d", order.ID),
		AmountCents:    order.AmountCents,
		PayAmountCents: order.PayAmountCents,
		Channel:        order.Channel,
		Status:         order.Status,
		SettleType:     order.SettleType,
	}
	if order.PaidAt != nil {
		payload.PaidAt = order.PaidAt.Unix()
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", style, err
	}
	return string(b), style, nil
}

func (s *NotifyService) resolveSecret(ctx context.Context, order *ent.Order) (string, error) {
	ak := strings.TrimSpace(order.AccessKey)
	if ak == "" || s.vault == nil {
		return "", fmt.Errorf("missing access_key for epay notify")
	}
	keys := secrethash.AccessKeyLookupCandidates(ak)
	if len(keys) == 0 {
		return "", fmt.Errorf("invalid access_key")
	}
	c, err := s.db.Ent().ApiCredential.Query().
		Where(apicredential.AccessKeyIn(keys...), apicredential.UserIDEQ(order.UserID)).
		Only(ctx)
	if err != nil {
		return "", err
	}
	return s.vault.Open(c.SecretHash)
}

func RegisterNotifyWorker(lc fx.Lifecycle, s *NotifyService, log *logger.Logger) {
	if s == nil {
		return
	}
	stop := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			go s.loop(stop)
			log.Info(ctx, "merchant notify worker started")
			return nil
		},
		OnStop: func(ctx context.Context) error {
			close(stop)
			return nil
		},
	})
}

func (s *NotifyService) loop(stop <-chan struct{}) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.drainPending(20)
		}
	}
}

func (s *NotifyService) drainPending(limit int) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	now := time.Now()
	jobs, err := s.db.Ent().MerchantNotifyJob.Query().
		Where(
			merchantnotifyjob.StatusEQ("pending"),
			merchantnotifyjob.Or(
				merchantnotifyjob.NextRetryAtIsNil(),
				merchantnotifyjob.NextRetryAtLTE(now),
			),
		).
		Order(ent.Asc(merchantnotifyjob.FieldCreatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		s.log.Warn(ctx, "merchant notify poll failed", "err", err)
		return
	}
	for _, j := range jobs {
		s.deliverJob(ctx, j)
	}
}

func (s *NotifyService) processOne(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	j, err := s.db.Ent().MerchantNotifyJob.Get(ctx, id)
	if err != nil {
		return
	}
	s.deliverJob(ctx, j)
}

func (s *NotifyService) deliverJob(ctx context.Context, j *ent.MerchantNotifyJob) {
	if j == nil || j.Status != "pending" {
		return
	}
	// epay：payload 为 query string → GET；open：JSON → POST
	isEpay := !strings.HasPrefix(strings.TrimSpace(j.Payload), "{")
	var req *http.Request
	var err error
	if isEpay {
		u := epay.AppendQuery(j.NotifyURL, j.Payload)
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			s.failAttempt(ctx, j, err.Error())
			return
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, j.NotifyURL, bytes.NewReader([]byte(j.Payload)))
		if err != nil {
			s.failAttempt(ctx, j, err.Error())
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-MqPay-Notify", "1")
		req.Header.Set("X-MqPay-Body-SHA256", sign.BodySHA256Hex([]byte(j.Payload)))
	}
	req.Header.Set("User-Agent", notifyHTTPUserAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		s.failAttempt(ctx, j, err.Error())
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()

	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if ok && isEpay {
		ok = epay.IsNotifySuccessBody(string(raw))
	}
	if ok {
		_, _ = s.db.Ent().MerchantNotifyJob.UpdateOneID(j.ID).
			SetStatus("done").
			SetAttempts(j.Attempts + 1).
			SetLastError("").
			ClearNextRetryAt().
			Save(ctx)
		s.log.Info(ctx, "merchant notify ok", "job_id", j.ID, "out_trade_no", j.OutTradeNo, "epay", isEpay)
		return
	}
	msg := fmt.Sprintf("status %d", resp.StatusCode)
	if isEpay {
		body := strings.TrimSpace(string(raw))
		if len(body) > 120 {
			body = body[:120]
		}
		msg = fmt.Sprintf("status %d body=%s", resp.StatusCode, body)
	}
	s.failAttempt(ctx, j, msg)
}

func (s *NotifyService) failAttempt(ctx context.Context, j *ent.MerchantNotifyJob, errMsg string) {
	attempts := j.Attempts + 1
	upd := s.db.Ent().MerchantNotifyJob.UpdateOneID(j.ID).
		SetAttempts(attempts).
		SetLastError(trimErr(errMsg, 500))
	if attempts >= j.MaxAttempts {
		upd.SetStatus("failed").ClearNextRetryAt()
		_, _ = upd.Save(ctx)
		s.log.Warn(ctx, "merchant notify failed permanently",
			"job_id", j.ID, "out_trade_no", j.OutTradeNo, "err", errMsg)
		return
	}
	shift := attempts - 1
	if shift > 9 {
		shift = 9
	}
	delay := time.Duration(1<<uint(shift)) * time.Second
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
	}
	next := time.Now().Add(delay)
	_, _ = upd.SetStatus("pending").SetNextRetryAt(next).Save(ctx)
	s.log.Warn(ctx, "merchant notify retry scheduled",
		"job_id", j.ID, "attempts", attempts, "next", next, "err", errMsg)
}

func trimErr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

type NotifyJobFilter struct {
	UserID *int64
	Status string
	Limit  int
}

func (s *NotifyService) ListJobs(ctx context.Context, f NotifyJobFilter) ([]*ent.MerchantNotifyJob, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := s.db.Ent().MerchantNotifyJob.Query().
		Order(ent.Desc(merchantnotifyjob.FieldCreatedAt)).
		Limit(limit)
	if f.UserID != nil {
		q = q.Where(merchantnotifyjob.UserIDEQ(*f.UserID))
	}
	if st := f.Status; st == "pending" || st == "done" || st == "failed" {
		q = q.Where(merchantnotifyjob.StatusEQ(st))
	}
	return q.All(ctx)
}

func (s *NotifyService) ReplayJob(ctx context.Context, jobID int64, userID int64) (*ent.MerchantNotifyJob, error) {
	j, err := s.db.Ent().MerchantNotifyJob.Get(ctx, jobID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if userID > 0 && j.UserID != userID {
		return nil, ErrNotFound
	}
	now := time.Now()
	j, err = s.db.Ent().MerchantNotifyJob.UpdateOneID(j.ID).
		SetStatus("pending").
		SetNextRetryAt(now).
		SetLastError("").
		Save(ctx)
	if err != nil {
		return nil, err
	}
	go s.processOne(j.ID)
	return j, nil
}

// NotifyIssueForOrder 已付订单是否存在通知失败/重试中（用于查单 status=2）。
func (s *NotifyService) NotifyIssueForOrder(ctx context.Context, orderID int64) bool {
	if s == nil || s.db == nil || orderID <= 0 {
		return false
	}
	j, err := s.db.Ent().MerchantNotifyJob.Query().
		Where(merchantnotifyjob.OrderIDEQ(orderID)).
		Order(ent.Desc(merchantnotifyjob.FieldCreatedAt)).
		First(ctx)
	if err != nil {
		return false
	}
	if j.Status == "failed" {
		return true
	}
	if j.Status == "pending" && j.Attempts > 0 {
		return true
	}
	return false
}

// BuildEpayReturnURL 支付成功回跳：附加与 notify 同组签名参数。
func (s *NotifyService) BuildEpayReturnURL(ctx context.Context, order *ent.Order) string {
	if order == nil || strings.TrimSpace(order.ReturnURL) == "" {
		return ""
	}
	if strings.ToLower(strings.TrimSpace(order.NotifyStyle)) != epay.NotifyStyleEpay {
		return order.ReturnURL
	}
	secret, err := s.resolveSecret(ctx, order)
	if err != nil {
		return order.ReturnURL
	}
	q := epay.BuildNotifyQuery(epay.NotifyParams{
		PID:         order.AccessKey,
		Type:        epay.ChannelToTypeName(order.Channel),
		OutTradeNo:  order.OutTradeNo,
		TradeNo:     epay.FormatTradeNo(order.ID),
		Money:       epay.FenToYuan(order.AmountCents),
		ReallyMoney: epay.FenToYuan(order.PayAmountCents),
		Name:        order.ProductName,
		Sitename:    order.Sitename,
		Param:       order.Param,
	}, secret)
	return epay.AppendQuery(order.ReturnURL, q)
}
