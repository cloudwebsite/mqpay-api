package v1

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"mqpay/api/ent"
	"mqpay/api/internal/pkg/epay"
	"mqpay/api/internal/runtimeconfig"
	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

// EpayCompatHandler 可选易支付兼容网关（feature flag 开启后注册）。
// 签名与 CF Worker 对齐：pid≈access_key，key=api_secret；type 别名含 rmbpay→dcep。
type EpayCompatHandler struct {
	orders *service.OrderService
	notify *service.NotifyService
	rt     *runtimeconfig.RuntimeConfig
}

func NewEpayCompatHandler(orders *service.OrderService, notify *service.NotifyService, rt *runtimeconfig.RuntimeConfig) *EpayCompatHandler {
	return &EpayCompatHandler{orders: orders, notify: notify, rt: rt}
}

// Create POST/GET /api/order/create、/submit.php、/submit
func (h *EpayCompatHandler) Create(c *gin.Context) {
	params := readEpayParams(c)
	pid := strings.TrimSpace(params["pid"])
	if pid == "" {
		logMissingEpayPID(c, params)
		epayFail(c, params, "缺少商户 ID")
		return
	}
	userID, accessKey, secret, err := h.orders.ResolveOpenSecret(c.Request.Context(), pid)
	if err != nil {
		if errors.Is(err, service.ErrUnauthorized) {
			epayFail(c, params, "商户不存在")
			return
		}
		epayFail(c, params, "商户密钥读取失败")
		return
	}
	if !epay.Verify(params, secret) {
		epayFail(c, params, "签名错误")
		return
	}

	res, err := h.createEpayOrder(c, userID, accessKey, params)
	if err != nil && errors.Is(err, service.ErrBusy) {
		// 金额槽瞬时占满 / 库锁：短等后重试一次，压偶发「订单创建失败」
		time.Sleep(80 * time.Millisecond)
		res, err = h.createEpayOrder(c, userID, accessKey, params)
	}
	if err != nil {
		slog.WarnContext(c.Request.Context(), "epay create failed",
			"out_trade_no", strings.TrimSpace(params["out_trade_no"]),
			"type", strings.TrimSpace(params["type"]),
			"err", err.Error(),
		)
		epayFail(c, params, mapEpayCreateMsg(err))
		return
	}

	payURL := res.PayURL
	if payURL == "" {
		base := trimRightSlash(h.rt.PayPublicBaseURL())
		payURL = base + "/checkout/" + formatInt64(res.Order.ID)
	}
	data := gin.H{
		"orderId":     formatInt64(res.Order.ID),
		"outTradeNo":  res.Order.OutTradeNo,
		"payType":     epay.ChannelToPayType(res.Order.Channel),
		"price":       epay.FenToYuan(res.Order.AmountCents),
		"reallyPrice": epay.FenToYuan(res.PayAmount),
		"payUrl":      payURL,
		"isAuto":      1,
		"payPage":     "/checkout/" + formatInt64(res.Order.ID),
	}
	if epayWantsJSON(c, params) {
		c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "成功", "data": data})
		return
	}
	c.Redirect(http.StatusFound, payURL)
}

// Mapi POST/GET /mapi.php —— API 下单，响应含 payurl/qrcode/urlscheme。
func (h *EpayCompatHandler) Mapi(c *gin.Context) {
	params := readEpayParams(c)
	pid := strings.TrimSpace(params["pid"])
	if pid == "" {
		logMissingEpayPID(c, params)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "缺少商户 ID"})
		return
	}
	userID, accessKey, secret, err := h.orders.ResolveOpenSecret(c.Request.Context(), pid)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "商户不存在"})
		return
	}
	if !epay.Verify(params, secret) {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "签名错误"})
		return
	}
	res, err := h.createEpayOrder(c, userID, accessKey, params)
	if err != nil && errors.Is(err, service.ErrBusy) {
		time.Sleep(80 * time.Millisecond)
		res, err = h.createEpayOrder(c, userID, accessKey, params)
	}
	if err != nil {
		slog.WarnContext(c.Request.Context(), "epay mapi create failed",
			"out_trade_no", strings.TrimSpace(params["out_trade_no"]),
			"type", strings.TrimSpace(params["type"]),
			"err", err.Error(),
		)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": mapEpayCreateMsg(err)})
		return
	}
	payURL := res.PayURL
	if payURL == "" {
		payURL = trimRightSlash(h.rt.PayPublicBaseURL()) + "/checkout/" + formatInt64(res.Order.ID)
	}
	out := gin.H{
		"code":         1,
		"msg":          "成功",
		"trade_no":     formatInt64(res.Order.ID),
		"out_trade_no": res.Order.OutTradeNo,
		"money":        epay.FenToYuan(res.Order.AmountCents),
		"payurl":       payURL,
	}
	if res.PayCode != nil && res.PayCode.Payload != nil {
		raw := strings.TrimSpace(*res.PayCode.Payload)
		if raw != "" {
			low := strings.ToLower(raw)
			if strings.HasPrefix(low, "weixin://") || strings.HasPrefix(low, "alipays://") || strings.HasPrefix(low, "alipay://") {
				out["urlscheme"] = raw
			} else {
				out["qrcode"] = raw
			}
		}
	}
	c.JSON(http.StatusOK, out)
}

func (h *EpayCompatHandler) createEpayOrder(c *gin.Context, userID int64, accessKey string, params map[string]string) (*service.CreateOrderResult, error) {
	outTradeNo := strings.TrimSpace(params["out_trade_no"])
	if outTradeNo == "" {
		return nil, fmt.Errorf("%w: out_trade_no", service.ErrInvalid)
	}
	ch, ok := epay.TypeToChannel(params["type"])
	if !ok {
		return nil, fmt.Errorf("%w: type", service.ErrInvalid)
	}
	fen, ok := epay.YuanToFen(params["money"])
	if !ok || fen <= 0 {
		return nil, fmt.Errorf("%w: money", service.ErrInvalid)
	}
	returnURL, ok := normalizeReturnURL(params["return_url"])
	if !ok {
		return nil, fmt.Errorf("%w: return_url", service.ErrInvalid)
	}
	name := strings.TrimSpace(params["name"])
	if len(name) > 128 {
		name = name[:128]
	}
	sitename := strings.TrimSpace(params["sitename"])
	if len(sitename) > 128 {
		sitename = sitename[:128]
	}
	param := strings.TrimSpace(params["param"])
	if len(param) > 256 {
		param = param[:256]
	}
	notifyURL := strings.TrimSpace(params["notify_url"])
	if len(notifyURL) > 512 {
		notifyURL = notifyURL[:512]
	}
	return h.orders.Create(c.Request.Context(), service.CreateOrderInput{
		UserID:      userID,
		OutTradeNo:  outTradeNo,
		AmountCents: fen,
		Channel:     ch,
		NotifyURL:   notifyURL,
		ReturnURL:   returnURL,
		NotifyStyle: epay.NotifyStyleEpay,
		AccessKey:   accessKey,
		ProductName: name,
		Sitename:    sitename,
		Param:       param,
	})
}

// Status GET /api/order/status?orderId=
func (h *EpayCompatHandler) Status(c *gin.Context) {
	orderID := strings.TrimSpace(c.Query("orderId"))
	if orderID == "" {
		orderID = strings.TrimSpace(c.Query("order_id"))
	}
	if orderID == "" {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "缺少订单号"})
		return
	}
	oid, err := strconv.ParseInt(orderID, 10, 64)
	if err != nil || oid <= 0 {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "订单不存在"})
		return
	}
	o, err := h.orders.GetByID(c.Request.Context(), oid)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "订单不存在"})
		return
	}
	expireAt := int64(0)
	if o.ExpireAt != nil {
		expireAt = o.ExpireAt.Unix()
	}
	var payTime interface{}
	if o.PaidAt != nil {
		payTime = o.PaidAt.Unix()
	}
	st := mapEpayOrderStatus(o)
	if st == 1 && h.notify != nil && h.notify.NotifyIssueForOrder(c.Request.Context(), o.ID) {
		st = 2
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 1,
		"data": gin.H{
			"status":    st,
			"truemoney": epay.FenToYuan(o.PayAmountCents),
			"payTime":   payTime,
			"expireAt":  expireAt,
			"now":       time.Now().Unix(),
		},
	})
}

// ApiPHP GET/POST /api.php?act=…
func (h *EpayCompatHandler) ApiPHP(c *gin.Context) {
	params := readEpayParams(c)
	act := strings.ToLower(strings.TrimSpace(params["act"]))
	if act == "" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "缺少 act"})
		return
	}
	if act == "refund" || act == "settle" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "不支持退款/结算（免签无托管资金）"})
		return
	}
	pid := strings.TrimSpace(params["pid"])
	key := strings.TrimSpace(params["key"])
	if pid == "" || key == "" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "缺少 pid/key"})
		return
	}
	userID, _, secret, err := h.orders.ResolveOpenSecret(c.Request.Context(), pid)
	if err != nil || subtle.ConstantTimeCompare([]byte(secret), []byte(key)) != 1 {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "商户认证失败"})
		return
	}

	switch act {
	case "query":
		c.JSON(http.StatusOK, gin.H{
			"code": 1, "msg": "succ",
			"pid": pid, "active": 1,
			"money": "0.00", "settle_money": "0.00", "orders": 0, "type": 1,
		})
	case "order":
		h.apiPHPOrder(c, userID, params)
	case "orders":
		h.apiPHPOrders(c, userID, params)
	case "notify":
		h.apiPHPNotify(c, userID, params)
	default:
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "不支持的 act=" + act})
	}
}

func (h *EpayCompatHandler) apiPHPOrder(c *gin.Context, userID int64, params map[string]string) {
	o, err := h.findEpayOrder(c, userID, params)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "订单不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "succ", "data": epayOrderRow(o)})
}

func (h *EpayCompatHandler) apiPHPOrders(c *gin.Context, userID int64, params map[string]string) {
	page, _ := strconv.Atoi(params["page"])
	limit, _ := strconv.Atoi(params["limit"])
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	list, err := h.orders.ListEpayOrders(c.Request.Context(), userID, page, limit)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "查询失败"})
		return
	}
	rows := make([]gin.H, 0, len(list))
	for _, o := range list {
		rows = append(rows, epayOrderRow(o))
	}
	c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "succ", "data": rows, "page": page, "limit": limit})
}

func (h *EpayCompatHandler) apiPHPNotify(c *gin.Context, userID int64, params map[string]string) {
	o, err := h.findEpayOrder(c, userID, params)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "订单不存在"})
		return
	}
	if o.Status != "paid" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "订单未支付"})
		return
	}
	if strings.TrimSpace(o.NotifyURL) == "" {
		c.JSON(http.StatusOK, gin.H{"code": -1, "msg": "订单无回调地址"})
		return
	}
	if h.notify != nil {
		h.notify.EnqueueOrderPaid(o)
	}
	c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "已重新通知"})
}

func (h *EpayCompatHandler) findEpayOrder(c *gin.Context, userID int64, params map[string]string) (*ent.Order, error) {
	if tn := strings.TrimSpace(params["trade_no"]); tn != "" {
		oid, err := strconv.ParseInt(tn, 10, 64)
		if err == nil && oid > 0 {
			o, err := h.orders.GetByID(c.Request.Context(), oid)
			if err == nil && o.UserID == userID {
				return o, nil
			}
		}
	}
	out := strings.TrimSpace(params["out_trade_no"])
	if out == "" {
		return nil, service.ErrNotFound
	}
	return h.orders.GetByOutTradeNo(c.Request.Context(), userID, out)
}

func epayOrderRow(o *ent.Order) gin.H {
	st := 0
	if o.Status == "paid" {
		st = 1
	}
	var end interface{}
	if o.PaidAt != nil {
		end = o.PaidAt.Unix()
	} else {
		end = 0
	}
	return gin.H{
		"trade_no":     formatInt64(o.ID),
		"out_trade_no": o.OutTradeNo,
		"name":         o.ProductName,
		"money":        epay.FenToYuan(o.AmountCents),
		"realmoney":    epay.FenToYuan(o.PayAmountCents),
		"type":         epay.ChannelToTypeName(o.Channel),
		"status":       st,
		"addtime":      o.CreatedAt.Unix(),
		"endtime":      end,
		"param":        o.Param,
	}
}

func readEpayParams(c *gin.Context) map[string]string {
	out := map[string]string{}
	req := c.Request
	if req == nil {
		return out
	}
	media := epayMediaType(req.Header.Get("Content-Type"))
	switch media {
	case "multipart/form-data":
		// ParseForm 对 multipart 不读正文，只调它会把 pid 读丢。
		_ = req.ParseMultipartForm(8 << 20)
	default:
		_ = req.ParseForm()
	}
	mergeEpayValues(out, req.PostForm)
	if req.MultipartForm != nil {
		mergeEpayValues(out, req.MultipartForm.Value)
	}
	mergeEpayValues(out, req.Form)
	if req.URL != nil {
		mergeEpayValues(out, req.URL.Query())
	}
	// 正文不是表单类型时 ParseForm 不会读 body（微信等偶发 text/plain 或空 Content-Type）。
	if media != "application/x-www-form-urlencoded" && media != "multipart/form-data" && media != "application/json" &&
		req.Body != nil && req.Method != http.MethodGet && req.Method != http.MethodHead {
		raw, _ := io.ReadAll(io.LimitReader(req.Body, 1<<20))
		mergeEpayRawBody(out, raw)
	}
	if media == "application/json" {
		var body map[string]interface{}
		if c.ShouldBindJSON(&body) == nil {
			for k, v := range body {
				if v == nil {
					continue
				}
				switch t := v.(type) {
				case string:
					mergeEpayOne(out, k, t)
				default:
					mergeEpayOne(out, k, stringifyEpay(t))
				}
			}
		}
	}
	// 个别客户端把商户号写成 PID。改名后不能留两份，否则验签会多一个字段。
	if strings.TrimSpace(out["pid"]) == "" {
		for _, k := range []string{"PID", "Pid"} {
			if v := strings.TrimSpace(out[k]); v != "" {
				out["pid"] = v
				delete(out, k)
				break
			}
		}
	}
	return out
}

func epayMediaType(ct string) string {
	media, _, err := mime.ParseMediaType(ct)
	if err != nil || media == "" {
		return strings.ToLower(strings.TrimSpace(ct))
	}
	return strings.ToLower(media)
}

func mergeEpayRawBody(dst map[string]string, raw []byte) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return
	}
	if raw[0] == '{' {
		var body map[string]interface{}
		if json.Unmarshal(raw, &body) != nil {
			return
		}
		for k, v := range body {
			if v == nil {
				continue
			}
			switch t := v.(type) {
			case string:
				mergeEpayOne(dst, k, t)
			default:
				mergeEpayOne(dst, k, stringifyEpay(t))
			}
		}
		return
	}
	if vs, err := url.ParseQuery(string(raw)); err == nil {
		mergeEpayValues(dst, vs)
	}
}

func mergeEpayValues(dst map[string]string, src url.Values) {
	for k, vs := range src {
		for _, v := range vs {
			if mergeEpayOne(dst, k, v) {
				break
			}
		}
	}
}

// mergeEpayOne 只写入非空值，且不覆盖已有非空值。
// 地址栏里的空 pid= 不能盖掉正文里的商户号。
func mergeEpayOne(dst map[string]string, key, value string) bool {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return false
	}
	if cur := strings.TrimSpace(dst[key]); cur != "" {
		return true
	}
	dst[key] = value
	return true
}

func logMissingEpayPID(c *gin.Context, params map[string]string) {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ctx := context.Background()
	method, ct := "", ""
	query := false
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
		method = c.Request.Method
		ct = c.GetHeader("Content-Type")
		query = c.Request.URL != nil && c.Request.URL.RawQuery != ""
	}
	slog.WarnContext(ctx, "epay missing pid",
		"method", method,
		"content_type", ct,
		"has_query", query,
		"keys", strings.Join(keys, ","),
	)
}

func stringifyEpay(v interface{}) string {
	switch t := v.(type) {
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func epayWantsJSON(c *gin.Context, params map[string]string) bool {
	if strings.Contains(strings.ToLower(c.GetHeader("Accept")), "application/json") {
		return true
	}
	if strings.EqualFold(params["format"], "json") {
		return true
	}
	// 非浏览器典型客户端默认 JSON
	ua := strings.ToLower(c.GetHeader("User-Agent"))
	if ua == "" || strings.Contains(ua, "curl") || strings.Contains(ua, "httpie") || strings.Contains(ua, "python") || strings.Contains(ua, "java") || strings.Contains(ua, "okhttp") {
		return true
	}
	return false
}

func epayFail(c *gin.Context, params map[string]string, msg string) {
	if epayWantsJSON(c, params) {
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": msg})
		return
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, fmt.Sprintf(`<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>下单失败</title></head>
<body style="font-family:sans-serif;padding:40px 20px;background:#f5f5f5">
<div style="max-width:420px;margin:0 auto;background:#fff;border-radius:12px;padding:28px;text-align:center">
<h1 style="font-size:17px;margin:0 0 12px">下单失败</h1>
<p style="color:#888;font-size:14px;line-height:1.7;margin:0">%s</p>
</div></body></html>`, html.EscapeString(msg)))
}

func mapEpayCreateMsg(err error) string {
	switch {
	case errors.Is(err, service.ErrBusy):
		return "渠道繁忙，请稍后重试"
	case errors.Is(err, service.ErrNoChannelDevice):
		return "暂无可用支付通道"
	case errors.Is(err, service.ErrNoPayCode):
		return "暂无收款码"
	case errors.Is(err, service.ErrConflict):
		return "商户订单号已存在"
	case errors.Is(err, service.ErrInsufficient):
		return "手续费余额不足"
	case errors.Is(err, service.ErrInvalid):
		return "参数错误"
	case ent.IsValidationError(err):
		return "参数错误"
	default:
		// 兜底仍用固定文案；具体原因已打 slog，勿把内部错误原文回给浏览器
		return "订单创建失败"
	}
}

// mapEpayOrderStatus 对齐 CF 数字状态：0 待支付 / 1 已支付 / 2 回调失败 / 3 过期。
func mapEpayOrderStatus(o *ent.Order) int {
	switch o.Status {
	case "paid":
		return 1
	case "expired", "closed":
		return 3
	case "pending":
		if o.ExpireAt != nil && time.Now().After(*o.ExpireAt) {
			return 3
		}
		return 0
	default:
		return 0
	}
}
