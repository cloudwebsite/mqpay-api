package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mqpay/api/ent"
	"mqpay/api/ent/amountlock"
	"mqpay/api/ent/apicredential"
	"mqpay/api/ent/order"
	"mqpay/api/ent/paycode"
	"mqpay/api/ent/paymentaccount"
	"mqpay/api/ent/user"
	"mqpay/api/ent/wallet"
	"mqpay/api/internal/db"
	"mqpay/api/internal/logger"
	"mqpay/api/internal/pkg/channels"
	"mqpay/api/internal/pkg/secretbox"
	"mqpay/api/internal/pkg/secrethash"
	"mqpay/api/internal/runtimeconfig"
	"mqpay/api/internal/snowflake"

	"go.uber.org/fx"
)

// isTransientDBErr 识别可重试的库锁/死锁（易被易支付兜底成「订单创建失败」）。
func isTransientDBErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, key := range []string{
		"database is locked",
		"sqlite_busy",
		"deadlock",
		"try restarting transaction",
		"lock wait timeout",
		"could not serialize",
	} {
		if strings.Contains(msg, key) {
			return true
		}
	}
	return false
}

// resolvePickFailure 选码失败：库里其实有码但金额槽占满 → ErrBusy；完全无码 → ErrNoPayCode。
func resolvePickFailure(ctx context.Context, tx *ent.Tx, accounts []*ent.PaymentAccount, channel string, amountCents int) error {
	for _, acc := range accounts {
		fixed, err := queryActivePayCode(ctx, tx, acc.ID, channel, "fixed", &amountCents)
		if err != nil {
			return err
		}
		if fixed != nil {
			return ErrBusy
		}
		floatCode, err := queryActivePayCode(ctx, tx, acc.ID, channel, "float", nil)
		if err != nil {
			return err
		}
		if floatCode != nil {
			return ErrBusy
		}
	}
	return ErrNoPayCode
}

type OrderService struct {
	db    *db.Client
	rt    *runtimeconfig.RuntimeConfig
	bot   *BotNotifyService
	vault *secretbox.Vault
}

func NewOrderService(db *db.Client, rt *runtimeconfig.RuntimeConfig, bot *BotNotifyService, vault *secretbox.Vault) *OrderService {
	return &OrderService{db: db, rt: rt, bot: bot, vault: vault}
}

func (s *OrderService) FindCredential(ctx context.Context, accessKey string) (*ent.ApiCredential, error) {
	keys := secrethash.AccessKeyLookupCandidates(accessKey)
	if len(keys) == 0 {
		return nil, ErrUnauthorized
	}
	c, err := s.db.Ent().ApiCredential.Query().Where(apicredential.AccessKeyIn(keys...)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}
	return c, nil
}

// ResolveOpenSecret 返回可用于 HMAC 的明文 API Secret（兼容加密落库与历史明文）。
func (s *OrderService) ResolveOpenSecret(ctx context.Context, accessKey string) (userID int64, key, secret string, err error) {
	c, err := s.FindCredential(ctx, accessKey)
	if err != nil {
		return 0, "", "", err
	}
	plain, err := s.vault.Open(c.SecretHash)
	if err != nil {
		return 0, "", "", err
	}
	return c.UserID, c.AccessKey, plain, nil
}

type CreateOrderInput struct {
	UserID      int64
	OutTradeNo  string
	AmountCents int
	Channel     string
	NotifyURL   string
	ReturnURL   string // 支付成功后收银台页面跳转地址（选填，仅 http/https）
	// 易支付元数据（Open API 可留空）
	NotifyStyle string // epay | open；空=open
	AccessKey   string // 易支付 pid
	ProductName string
	Sitename    string
	Param       string
}

type CreateOrderResult struct {
	Order       *ent.Order
	PayCode     *ent.PayCode
	Account     *ent.PaymentAccount
	PayAmount   int
	CallbackURL string
	PayURL      string // 收银台页，可直接打开展示二维码
	ExpireIn    int64  // 距过期剩余秒数
}

func (s *OrderService) Create(ctx context.Context, in CreateOrderInput) (*CreateOrderResult, error) {
	in.OutTradeNo = strings.TrimSpace(in.OutTradeNo)
	if in.OutTradeNo == "" || in.AmountCents <= 0 {
		return nil, fmt.Errorf("%w: out_trade_no/amount", ErrInvalid)
	}
	ch, ok := channels.Canonical(in.Channel)
	if !ok {
		return nil, fmt.Errorf("%w: channel", ErrInvalid)
	}
	in.Channel = ch

	u, err := s.db.Ent().User.Get(ctx, in.UserID)
	if err != nil {
		return nil, err
	}
	if u.Status != "active" {
		return nil, fmt.Errorf("%w: user disabled", ErrInvalid)
	}
	fee := FeeCents(in.AmountCents, u.FeeRateBps)
	w, err := s.db.Ent().Wallet.Query().Where(wallet.UserIDEQ(u.ID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	if w.BalanceCents < fee {
		s.bot.EnqueueFeeInsufficient(u.ID, in.OutTradeNo, in.AmountCents, fee, w.BalanceCents)
		return nil, ErrInsufficient
	}

	// 幂等：同商户同 out_trade_no 已存在且金额/渠道一致 → 直接复用（表单重复提交 / 浏览器后退重放）
	if reused, e := s.reuseCompatibleOrder(ctx, u.ID, in); e != nil || reused != nil {
		return reused, e
	}

	ttl := s.rt.PayLockTTLSeconds()
	if ttl <= 0 {
		ttl = 300
	}
	expireAt := time.Now().Add(time.Duration(ttl) * time.Second)

	var result *CreateOrderResult
	err = s.db.WithTx(ctx, func(tx *ent.Tx) error {
		allAcc, err := tx.PaymentAccount.Query().
			Where(
				paymentaccount.UserIDEQ(u.ID),
				paymentaccount.StatusEQ("active"),
			).
			All(ctx)
		if err != nil {
			return err
		}
		accounts := FilterAccountsByChannel(allAcc, in.Channel)
		if len(accounts) == 0 {
			return fmt.Errorf("%w:%s", ErrNoChannelDevice, in.Channel)
		}

		// 优先 App 在线账户
		sorted := prioritizeOnline(accounts)

		var chosenAcc *ent.PaymentAccount
		var chosenCode *ent.PayCode
		var payAmount int
		var offset int

		for _, acc := range sorted {
			code, amt, off, ok, err := pickCodeAndAmount(ctx, tx, u, acc.ID, in.Channel, in.AmountCents, expireAt)
			if err != nil {
				return err
			}
			if !ok || code == nil {
				continue
			}
			chosenAcc = acc
			chosenCode = code
			payAmount = amt
			offset = off
			break
		}
			if chosenAcc == nil || chosenCode == nil {
				return resolvePickFailure(ctx, tx, sorted, in.Channel, in.AmountCents)
			}

			oid, err := snowflake.NextID()
			if err != nil {
				return err
			}
			notifyStyle := strings.ToLower(strings.TrimSpace(in.NotifyStyle))
			if notifyStyle != "epay" {
				notifyStyle = "open"
			}
			notifyURL := strings.TrimSpace(in.NotifyURL)
			if len(notifyURL) > 512 {
				notifyURL = notifyURL[:512]
			}
			returnURL := strings.TrimSpace(in.ReturnURL)
			if len(returnURL) > 512 {
				returnURL = returnURL[:512]
			}
			o, err := tx.Order.Create().
				SetID(oid).
				SetUserID(u.ID).
				SetPurpose(PurposeCollect).
				SetOutTradeNo(in.OutTradeNo).
				SetAmountCents(in.AmountCents).
				SetPayAmountCents(payAmount).
				SetAdjustOffsetCents(offset).
				SetChannel(in.Channel).
				SetStatus("pending").
				SetNotifyURL(notifyURL).
				SetReturnURL(returnURL).
				SetNotifyStyle(notifyStyle).
				SetAccessKey(strings.TrimSpace(in.AccessKey)).
				SetProductName(strings.TrimSpace(in.ProductName)).
				SetSitename(strings.TrimSpace(in.Sitename)).
				SetParam(strings.TrimSpace(in.Param)).
				SetPayCodeID(chosenCode.ID).
				SetAccountID(chosenAcc.ID).
				SetSettleType("auto").
				SetExpireAt(expireAt).
				Save(ctx)
			if err != nil {
				return err
			}
			lid, err := snowflake.NextID()
			if err != nil {
				return err
			}
			_, err = tx.AmountLock.Create().
				SetID(lid).
				SetUserID(u.ID).
				SetChannel(in.Channel).
				SetPayAmountCents(payAmount).
				SetOrderID(o.ID).
				SetLockedUntil(expireAt).
				Save(ctx)
			if err != nil {
				return err
			}

			result = s.buildCreateResult(o, chosenCode, chosenAcc)
			return nil
		})
		if err != nil {
			// 并发双提：唯一键冲突时回落幂等复用，避免偶发「商户订单号已存在」
			if ent.IsConstraintError(err) {
				if reused, e := s.reuseCompatibleOrder(ctx, u.ID, in); e != nil || reused != nil {
					return reused, e
				}
				// 非 out_trade_no 冲突或复用窗口未就绪 → 可重试繁忙，勿落「订单创建失败」
				return nil, ErrBusy
			}
			if isTransientDBErr(err) {
				return nil, ErrBusy
			}
			if ent.IsValidationError(err) {
				return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
			}
			return nil, err
		}
		return result, nil
	}

// reuseCompatibleOrder 同商户 out_trade_no 已存在时：金额+渠道一致则复用；否则 ErrConflict。
// 返回 (nil, nil) 表示尚不存在，可继续新建。
func (s *OrderService) reuseCompatibleOrder(ctx context.Context, userID int64, in CreateOrderInput) (*CreateOrderResult, error) {
	o, err := s.db.Ent().Order.Query().
		Where(order.UserIDEQ(userID), order.OutTradeNoEQ(in.OutTradeNo)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if o.AmountCents != in.AmountCents || o.Channel != in.Channel {
		return nil, ErrConflict
	}
	var code *ent.PayCode
	if o.PayCodeID != nil {
		code, _ = s.db.Ent().PayCode.Get(ctx, *o.PayCodeID)
	}
	var acc *ent.PaymentAccount
	if o.AccountID != nil {
		acc, _ = s.db.Ent().PaymentAccount.Get(ctx, *o.AccountID)
	}
	return s.buildCreateResult(o, code, acc), nil
}

func (s *OrderService) buildCreateResult(o *ent.Order, code *ent.PayCode, acc *ent.PaymentAccount) *CreateOrderResult {
	base := s.rt.PayPublicBaseURL()
	expireIn := int64(0)
	if o.ExpireAt != nil {
		expireIn = int64(time.Until(*o.ExpireAt).Seconds())
		if expireIn < 0 {
			expireIn = 0
		}
	}
	res := &CreateOrderResult{
		Order:     o,
		PayCode:   code,
		Account:   acc,
		PayAmount: o.PayAmountCents,
		PayURL:    fmt.Sprintf("%s/checkout/%d", base, o.ID),
		ExpireIn:  expireIn,
	}
	if acc != nil {
		res.CallbackURL = fmt.Sprintf("%s/app/push/%s", base, acc.CallbackID)
	}
	return res
}

func prioritizeOnline(accounts []*ent.PaymentAccount) []*ent.PaymentAccount {
	online := make([]*ent.PaymentAccount, 0, len(accounts))
	offline := make([]*ent.PaymentAccount, 0, len(accounts))
	threshold := time.Now().Add(-AppOnlineWindow)
	for _, a := range accounts {
		if a.AppLastSeenAt != nil && a.AppLastSeenAt.After(threshold) {
			online = append(online, a)
		} else {
			offline = append(offline, a)
		}
	}
	return append(online, offline...)
}

// pickCodeAndAmount 优先同金额固额码；没有再用任意金额码。
func pickCodeAndAmount(
	ctx context.Context,
	tx *ent.Tx,
	u *ent.User,
	accountID int64,
	channel string,
	amountCents int,
	until time.Time,
) (code *ent.PayCode, payAmount, offset int, ok bool, err error) {
	fixedCode, err := queryActivePayCode(ctx, tx, accountID, channel, "fixed", &amountCents)
	if err != nil {
		return nil, 0, 0, false, err
	}
	if fixedCode != nil {
		busy, err := hasActiveLock(ctx, tx, u.ID, channel, amountCents)
		if err != nil {
			return nil, 0, 0, false, err
		}
		if !busy {
			return fixedCode, amountCents, 0, true, nil
		}
	}

	floatCode, err := queryActivePayCode(ctx, tx, accountID, channel, "float", nil)
	if err != nil {
		return nil, 0, 0, false, err
	}
	if floatCode == nil {
		return nil, 0, 0, false, nil
	}
	amt, off, allocated, err := allocateAmount(ctx, tx, u, channel, amountCents, until)
	if err != nil {
		return nil, 0, 0, false, err
	}
	if !allocated {
		return nil, 0, 0, false, nil
	}
	return floatCode, amt, off, true, nil
}

func queryActivePayCode(
	ctx context.Context,
	tx *ent.Tx,
	accountID int64,
	channel, codeType string,
	fixedAmount *int,
) (*ent.PayCode, error) {
	q := tx.PayCode.Query().Where(
		paycode.AccountIDEQ(accountID),
		paycode.StatusEQ("active"),
		paycode.CodeTypeEQ(codeType),
		paycode.Or(paycode.ChannelEQ(channel), paycode.ChannelEQ("")),
	)
	if codeType == "fixed" {
		if fixedAmount == nil || *fixedAmount <= 0 {
			return nil, nil
		}
		q = q.Where(paycode.AmountCentsEQ(*fixedAmount))
	}
	codes, err := q.Limit(1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(codes) == 0 {
		return nil, nil
	}
	return codes[0], nil
}

// pickFloatCode 保留给仅需任意金额码的场景。
func pickFloatCode(ctx context.Context, tx *ent.Tx, accountID int64, channel string) (*ent.PayCode, error) {
	code, err := queryActivePayCode(ctx, tx, accountID, channel, "float", nil)
	if err != nil {
		return nil, err
	}
	if code == nil {
		return nil, ErrNoPayCode
	}
	return code, nil
}

func allocateAmount(ctx context.Context, tx *ent.Tx, u *ent.User, channel string, base int, until time.Time) (pay int, offset int, ok bool, err error) {
	if !u.AdjustEnabled {
		// 不微调：尝试占用 base 本身
		busy, err := hasActiveLock(ctx, tx, u.ID, channel, base)
		if err != nil {
			return 0, 0, false, err
		}
		if busy {
			return 0, 0, false, nil
		}
		return base, 0, true, nil
	}
	step := u.AdjustStepCents
	if step <= 0 {
		step = 1
	}
	maxOff := u.AdjustMaxOffsetCents
	if maxOff <= 0 {
		maxOff = 50
	}
	dir := strings.ToLower(u.AdjustDirection)
	if dir != "dec" {
		dir = "inc"
	}

	// 含 0 偏移
	candidates := make([]int, 0, maxOff/step+1)
	candidates = append(candidates, 0)
	for o := step; o <= maxOff; o += step {
		candidates = append(candidates, o)
	}

	for _, o := range candidates {
		var amt int
		if dir == "dec" {
			amt = base - o
		} else {
			amt = base + o
		}
		if amt <= 0 {
			continue
		}
		busy, err := hasActiveLock(ctx, tx, u.ID, channel, amt)
		if err != nil {
			return 0, 0, false, err
		}
		if busy {
			continue
		}
		off := o
		if dir == "dec" {
			off = -o
		}
		_ = until
		return amt, off, true, nil
	}
	return 0, 0, false, nil
}

func hasActiveLock(ctx context.Context, tx *ent.Tx, userID int64, channel string, payAmount int) (bool, error) {
	now := time.Now()
	return tx.AmountLock.Query().
		Where(
			amountlock.UserIDEQ(userID),
			amountlock.ChannelEQ(channel),
			amountlock.PayAmountCentsEQ(payAmount),
			amountlock.LockedUntilGT(now),
		).
		Exist(ctx)
}

	// CleanupStaleAmountLocks 清理已无占用意义的金额锁：
	// 1) 已过期；2) 关联订单已非 pending（含历史已支付未释放）；3) 订单已不存在。
	// SQL 用 MySQL/SQLite 双方言可跑的写法（避免 DELETE al FROM … 仅 MySQL）。
	func (s *OrderService) CleanupStaleAmountLocks(ctx context.Context) (int64, error) {
		res, err := s.db.DB().ExecContext(ctx, `
DELETE FROM amount_locks
WHERE locked_until <= ?
   OR NOT EXISTS (
     SELECT 1 FROM orders o
     WHERE o.id = amount_locks.order_id AND o.status = 'pending'
   )`, time.Now())
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}

// RegisterAmountLockCleanup 启动时清一次历史脏锁，并周期性清过期锁。
func RegisterAmountLockCleanup(lc fx.Lifecycle, s *OrderService, log *logger.Logger) {
	if s == nil {
		return
	}
	stop := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			n, err := s.CleanupStaleAmountLocks(ctx)
			if err != nil {
				log.Warn(ctx, "amount lock cleanup failed", "error", err.Error())
			} else if n > 0 {
				log.Info(ctx, "amount lock cleanup", "deleted", n)
			}
			go func() {
				t := time.NewTicker(60 * time.Second)
				defer t.Stop()
				for {
					select {
					case <-stop:
						return
					case <-t.C:
						cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						_, _ = s.CleanupStaleAmountLocks(cctx)
						cancel()
					}
				}
			}()
			return nil
		},
		OnStop: func(context.Context) error {
			close(stop)
			return nil
		},
	})
}

func (s *OrderService) GetByID(ctx context.Context, orderID int64) (*ent.Order, error) {
	o, err := s.db.Ent().Order.Get(ctx, orderID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return o, nil
}

func (s *OrderService) GetPayCode(ctx context.Context, payCodeID int64) (*ent.PayCode, error) {
	c, err := s.db.Ent().PayCode.Get(ctx, payCodeID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (s *OrderService) GetByOutTradeNo(ctx context.Context, userID int64, outTradeNo string) (*ent.Order, error) {
	o, err := s.db.Ent().Order.Query().
		Where(order.UserIDEQ(userID), order.OutTradeNoEQ(outTradeNo)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return o, nil
}

// ListEpayOrders 易支付 api.php?act=orders 分页（按创建时间倒序）。
func (s *OrderService) ListEpayOrders(ctx context.Context, userID int64, page, limit int) ([]*ent.Order, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	return s.db.Ent().Order.Query().
		Where(order.UserIDEQ(userID), order.PurposeEQ(PurposeCollect)).
		Order(ent.Desc(order.FieldCreatedAt)).
		Offset((page - 1) * limit).
		Limit(limit).
		All(ctx)
}

func (s *OrderService) LoadUser(ctx context.Context, userID int64) (*ent.User, error) {
	return s.db.Ent().User.Query().Where(user.IDEQ(userID)).Only(ctx)
}
