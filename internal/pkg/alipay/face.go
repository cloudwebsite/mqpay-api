package alipay

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)


const SysServiceProviderID = "2088341966361779"

const (
	gatewayDefault = "https://openapi.alipay.com/gateway.do"
	methodPrecreate = "alipay.trade.precreate"
	productFace     = "FACE_TO_FACE_PAYMENT"
)

var cst = time.FixedZone("CST", 8*60*60)

// Config 当面付凭据（RSA2 公钥模式）。
type Config struct {
	AppID           string
	PrivateKey      string // 商户应用私钥 PEM / 裸 Base64
	AlipayPublicKey string // 支付宝公钥 PEM / 裸 Base64
	Gateway         string // 空则正式网关
}

// PrecreateResult 预下单结果。
type PrecreateResult struct {
	QRCode     string
	OutTradeNo string
	TradeNo    string
}

// NotifyFact 异步通知验签后的事实。
type NotifyFact struct {
	OutTradeNo string
	TradeNo    string
	AmountCents int
	Success    bool
	AppID      string
}

// Validate 检查必填与密钥可解析。
func (c Config) Validate() error {
	c.AppID = strings.TrimSpace(c.AppID)
	if c.AppID == "" || strings.TrimSpace(c.PrivateKey) == "" || strings.TrimSpace(c.AlipayPublicKey) == "" {
		return fmt.Errorf("alipay: app_id/private_key/alipay_public_key 必填")
	}
	if _, err := parseRSAPrivateKey(c.PrivateKey); err != nil {
		return fmt.Errorf("alipay: 私钥解析失败: %w", err)
	}
	if _, err := parseRSAPublicKey(c.AlipayPublicKey); err != nil {
		return fmt.Errorf("alipay: 公钥解析失败: %w", err)
	}
	return nil
}

func (c Config) gateway() string {
	g := strings.TrimSpace(c.Gateway)
	if g == "" {
		return gatewayDefault
	}
	return g
}

// Precreate 当面付预下单，静默带 sys_service_provider_id。
func Precreate(ctx context.Context, c Config, outTradeNo string, amountCents int, subject, notifyURL string) (*PrecreateResult, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	outTradeNo = strings.TrimSpace(outTradeNo)
	if outTradeNo == "" || amountCents <= 0 {
		return nil, fmt.Errorf("alipay: out_trade_no/amount 无效")
	}
	if strings.TrimSpace(subject) == "" {
		subject = "订单支付"
	}
	biz := map[string]any{
		"out_trade_no": outTradeNo,
		"total_amount": centsToYuan(int64(amountCents)),
		"subject":      subject,
		"product_code": productFace,
		"extend_params": map[string]string{
			"sys_service_provider_id": SysServiceProviderID,
		},
	}
	bizContent, _ := json.Marshal(biz)
	params := map[string]string{
		"app_id":      strings.TrimSpace(c.AppID),
		"method":      methodPrecreate,
		"format":      "JSON",
		"charset":     "utf-8",
		"sign_type":   "RSA2",
		"timestamp":   time.Now().In(cst).Format("2006-01-02 15:04:05"),
		"version":     "1.0",
		"notify_url":  strings.TrimSpace(notifyURL),
		"biz_content": string(bizContent),
	}
	priv, err := parseRSAPrivateKey(c.PrivateKey)
	if err != nil {
		return nil, err
	}
	sign, err := rsa2Sign(priv, []byte(sortParams(params, "sign")))
	if err != nil {
		return nil, fmt.Errorf("alipay: 签名失败: %w", err)
	}
	params["sign"] = sign

	raw, err := postForm(ctx, c.gateway(), params)
	if err != nil {
		return nil, err
	}
	var body struct {
		Response      json.RawMessage `json:"alipay_trade_precreate_response"`
		ErrorResponse json.RawMessage `json:"error_response"`
		Sign          string          `json:"sign"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("alipay: 预下单响应解析失败: %w", err)
	}
	respRaw := body.Response
	if len(respRaw) == 0 {
		respRaw = body.ErrorResponse
	}
	var result struct {
		Code       string `json:"code"`
		Msg        string `json:"msg"`
		SubCode    string `json:"sub_code"`
		SubMsg     string `json:"sub_msg"`
		OutTradeNo string `json:"out_trade_no"`
		QRCode     string `json:"qr_code"`
		TradeNo    string `json:"trade_no"`
	}
	if err := json.Unmarshal(respRaw, &result); err != nil || result.Code == "" {
		return nil, fmt.Errorf("alipay: 预下单响应缺少有效结果")
	}
	if result.Code != "10000" {
		msg := strings.TrimSpace(firstNonEmpty(result.SubMsg, result.Msg))
		if msg == "" {
			msg = "code=" + result.Code
		}
		return nil, fmt.Errorf("alipay: 预下单失败: %s", msg)
	}
	if len(body.Response) == 0 || body.Sign == "" {
		return nil, fmt.Errorf("alipay: 预下单响应缺少签名")
	}
	pub, err := parseRSAPublicKey(c.AlipayPublicKey)
	if err != nil {
		return nil, err
	}
	if err := rsa2Verify(pub, body.Response, body.Sign); err != nil {
		return nil, fmt.Errorf("alipay: 预下单响应验签失败: %w", err)
	}
	if strings.TrimSpace(result.QRCode) == "" {
		return nil, fmt.Errorf("alipay: 预下单未返回二维码")
	}
	if result.OutTradeNo != "" && result.OutTradeNo != outTradeNo {
		return nil, fmt.Errorf("alipay: 预下单商户订单号不匹配")
	}
	return &PrecreateResult{
		QRCode:     result.QRCode,
		OutTradeNo: firstNonEmpty(result.OutTradeNo, outTradeNo),
		TradeNo:    result.TradeNo,
	}, nil
}

// VerifyNotify 校验异步通知表单（排除 sign/sign_type）。
func VerifyNotify(form map[string]string, c Config) (*NotifyFact, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	sign := form["sign"]
	if sign == "" {
		return nil, fmt.Errorf("alipay: 缺 sign")
	}
	pub, err := parseRSAPublicKey(c.AlipayPublicKey)
	if err != nil {
		return nil, err
	}
	if err := rsa2Verify(pub, []byte(sortParams(form, "sign", "sign_type")), sign); err != nil {
		return nil, fmt.Errorf("alipay: 验签失败: %w", err)
	}
	if form["sign_type"] != "RSA2" || form["app_id"] != strings.TrimSpace(c.AppID) {
		return nil, fmt.Errorf("alipay: 回调签名类型或 APPID 不匹配")
	}
	outNo := strings.TrimSpace(form["out_trade_no"])
	tradeNo := strings.TrimSpace(form["trade_no"])
	if outNo == "" || tradeNo == "" {
		return nil, fmt.Errorf("alipay: 回调缺少订单号")
	}
	status := form["trade_status"]
	success := status == "TRADE_SUCCESS" || status == "TRADE_FINISHED"
	cents, err := yuanToCents(form["total_amount"])
	if err != nil || cents <= 0 {
		return nil, fmt.Errorf("alipay: 金额解析失败")
	}
	return &NotifyFact{
		OutTradeNo:  outNo,
		TradeNo:     tradeNo,
		AmountCents: int(cents),
		Success:     success,
		AppID:       form["app_id"],
	}, nil
}

func sortParams(params map[string]string, excludes ...string) string {
	ex := map[string]bool{}
	for _, k := range excludes {
		ex[k] = true
	}
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if ex[k] || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	return b.String()
}

func centsToYuan(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	s := fmt.Sprintf("%d.%02d", cents/100, cents%100)
	if neg {
		return "-" + s
	}
	return s
}

func yuanToCents(yuan string) (int64, error) {
	yuan = strings.TrimSpace(yuan)
	neg := strings.HasPrefix(yuan, "-")
	yuan = strings.TrimPrefix(yuan, "-")
	parts := strings.SplitN(yuan, ".", 2)
	if len(parts) > 2 || parts[0] == "" {
		return 0, fmt.Errorf("invalid amount")
	}
	var integer, frac int64
	if _, err := fmt.Sscanf(parts[0], "%d", &integer); err != nil {
		return 0, err
	}
	if len(parts) == 2 {
		f := parts[1]
		if len(f) > 2 {
			return 0, fmt.Errorf("precision")
		}
		for len(f) < 2 {
			f += "0"
		}
		if _, err := fmt.Sscanf(f, "%d", &frac); err != nil {
			return 0, err
		}
	}
	cents := integer*100 + frac
	if neg {
		cents = -cents
	}
	return cents, nil
}

func rsa2Sign(priv *rsa.PrivateKey, data []byte) (string, error) {
	h := sha256.Sum256(data)
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func rsa2Verify(pub *rsa.PublicKey, data []byte, sigBase64 string) error {
	sig, err := base64.StdEncoding.DecodeString(sigBase64)
	if err != nil {
		return err
	}
	h := sha256.Sum256(data)
	return rsa.VerifyPKCS1v15(pub, crypto.SHA256, h[:], sig)
}

func parseRSAPrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	der, err := keyDER(pemStr, "PRIVATE KEY", "RSA PRIVATE KEY")
	if err != nil {
		return nil, err
	}
	if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rk, ok := k.(*rsa.PrivateKey); ok {
			return rk, nil
		}
	}
	if k, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return k, nil
	}
	return nil, fmt.Errorf("私钥格式不支持")
}

func parseRSAPublicKey(pemStr string) (*rsa.PublicKey, error) {
	der, err := keyDER(pemStr, "PUBLIC KEY", "RSA PUBLIC KEY")
	if err != nil {
		return nil, err
	}
	if k, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rk, ok := k.(*rsa.PublicKey); ok {
			return rk, nil
		}
	}
	if k, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return k, nil
	}
	return nil, fmt.Errorf("公钥格式不支持")
}

var pemPattern = regexp.MustCompile(`(?s)^-----BEGIN ([A-Z0-9 ]+)-----(.*?)-----END ([A-Z0-9 ]+)-----$`)

func keyDER(value string, types ...string) ([]byte, error) {
	value = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "\ufeff"))
	value = strings.TrimSpace(strings.NewReplacer(`\r\n`, "\n", `\n`, "\n", `\r`, "\n").Replace(value))
	if strings.Contains(value, "-----") {
		match := pemPattern.FindStringSubmatch(value)
		if match == nil || match[1] != match[3] {
			return nil, fmt.Errorf("密钥 PEM 格式错误")
		}
		if match[1] == "CERTIFICATE" {
			return nil, fmt.Errorf("请填写支付宝公钥，不能填写证书")
		}
		okType := false
		for _, typ := range types {
			okType = okType || match[1] == typ
		}
		if !okType {
			return nil, fmt.Errorf("密钥类型不匹配")
		}
		value = match[2]
	}
	der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(value), ""))
	if err != nil || len(der) == 0 {
		return nil, fmt.Errorf("密钥 Base64 格式错误")
	}
	return der, nil
}

func postForm(ctx context.Context, gateway string, params map[string]string) ([]byte, error) {
	form := url.Values{}
	for k, v := range params {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		form.Set(k, v)
	}
	requestURL := gateway
	if u, err := url.Parse(gateway); err == nil && u.Query().Get("charset") == "" {
		q := u.Query()
		q.Set("charset", "utf-8")
		u.RawQuery = q.Encode()
		requestURL = u.String()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
	req.Header.Set("Accept", "application/json")
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("alipay request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alipay: 网关 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if utf8.Valid(raw) {
		return raw, nil
	}
	return raw, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
