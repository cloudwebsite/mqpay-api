package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"

	"mqpay/api/internal/logger"
	"mqpay/api/internal/runtimeconfig"
)

type Mailer struct {
	rt  *runtimeconfig.RuntimeConfig
	log *logger.Logger
	hc  *http.Client
}

type SendResult struct {
	// DevPrint=true 表示未真正发信，仅写入服务端日志（本地/调试）
	DevPrint bool
	Via      string // direct | proxy | dev_print
}

func NewMailer(rt *runtimeconfig.RuntimeConfig, log *logger.Logger) *Mailer {
	return &Mailer{
		rt:  rt,
		log: log,
		hc:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (m *Mailer) Send(ctx context.Context, to, subject, body string) (SendResult, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return SendResult{}, fmt.Errorf("empty recipient")
	}
	smtpCfg := m.rt.SMTP()
	host := strings.TrimSpace(smtpCfg.Host)
	if host == "" {
		mode := strings.ToLower(strings.TrimSpace(m.rt.ServerMode()))
		if smtpCfg.DevPrint || mode == "local" {
			m.log.Info(ctx, "smtp disabled; print mail", "to", to, "subject", subject, "body", body)
			return SendResult{DevPrint: true, Via: "dev_print"}, nil
		}
		return SendResult{}, fmt.Errorf("smtp not configured")
	}
	from := strings.TrimSpace(smtpCfg.From)
	if from == "" {
		from = strings.TrimSpace(smtpCfg.User)
	}
	if from == "" {
		return SendResult{}, fmt.Errorf("smtp from empty")
	}
	port := smtpCfg.Port
	if port <= 0 {
		port = 587
	}

	delivery := runtimeconfig.NormalizeSMTPDelivery(smtpCfg.Delivery)
	proxyURL := normalizeProxyMailURL(smtpCfg.ProxyURL)
	hasProxy := proxyURL != ""

	tryProxy := func() error {
		if !hasProxy {
			return fmt.Errorf("smtp proxy not configured")
		}
		return m.sendViaProxy(ctx, proxyURL, smtpCfg.ProxyKey, host, port, smtpCfg.User, smtpCfg.Password, from, to, subject, body)
	}
	tryDirect := func() error {
		return m.sendDirect(ctx, host, port, smtpCfg.User, smtpCfg.Password, from, to, subject, body)
	}

	switch delivery {
	case "direct":
		if err := tryDirect(); err != nil {
			return SendResult{}, err
		}
		return SendResult{Via: "direct"}, nil
	case "proxy":
		if err := tryProxy(); err != nil {
			return SendResult{}, err
		}
		return SendResult{Via: "proxy"}, nil
	default: // auto：有代理先走代理，失败回退直连
		if hasProxy {
			if err := tryProxy(); err == nil {
				return SendResult{Via: "proxy"}, nil
			} else if m.log != nil {
				m.log.Warn(ctx, "smtp proxy failed; fallback direct", "err", err)
			}
		}
		if err := tryDirect(); err != nil {
			return SendResult{}, err
		}
		return SendResult{Via: "direct"}, nil
	}
}

func (m *Mailer) sendDirect(ctx context.Context, host string, port int, user, pass, from, to, subject, body string) error {
	addr := fmt.Sprintf("%s:%d", host, port)
	msg := strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	var auth smtp.Auth
	if strings.TrimSpace(user) != "" {
		auth = smtp.PlainAuth("", user, pass, host)
	}
	if err := sendMail(addr, host, port, auth, from, []string{to}, []byte(msg)); err != nil {
		if m.log != nil {
			m.log.Error(ctx, "smtp send failed", "addr", addr, "to", to, "err", err)
		}
		return fmt.Errorf("smtp send: %w", err)
	}
	return nil
}

// sendViaProxy 对接 https://github.com/cloudwebsite/smtp-email-proxy ：POST /mail，body 带 smtp_*。
func (m *Mailer) sendViaProxy(ctx context.Context, mailURL, accessKey, host string, port int, user, pass, from, to, subject, body string) error {
	secure := port == 465
	payload := map[string]any{
		"smtp_host":   host,
		"smtp_port":   port,
		"smtp_secure": secure,
		"smtp_user":   user,
		"smtp_pass":   pass,
		"from":        from,
		"to":          to,
		"subject":     subject,
		"text":        body,
	}
	if name := fromDisplayName(from); name != "" {
		payload["from_name"] = name
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mailURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if k := strings.TrimSpace(accessKey); k != "" {
		req.Header.Set("x-access-key", k)
	}
	hc := m.hc
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		if m.log != nil {
			m.log.Error(ctx, "smtp proxy request failed", "url", mailURL, "to", to, "err", err)
		}
		return fmt.Errorf("smtp proxy: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300 && (parsed.Code == 0 || parsed.Success)
	if !ok {
		msg := strings.TrimSpace(parsed.Msg)
		if msg == "" {
			msg = strings.TrimSpace(parsed.Message)
		}
		if msg == "" {
			msg = strings.TrimSpace(string(respBody))
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if m.log != nil {
			m.log.Error(ctx, "smtp proxy rejected", "url", mailURL, "status", resp.StatusCode, "code", parsed.Code, "msg", msg)
		}
		return fmt.Errorf("smtp proxy status %d code=%d %s", resp.StatusCode, parsed.Code, msg)
	}
	return nil
}

// normalizeProxyMailURL：根域名补 /mail；已带 /mail 或 /api/mail 则保留。
func normalizeProxyMailURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		// 容错：无 scheme 时原样裁剪后尝试补 /mail
		s := strings.TrimRight(raw, "/")
		low := strings.ToLower(s)
		if strings.HasSuffix(low, "/mail") || strings.HasSuffix(low, "/api/mail") {
			return s
		}
		return s + "/mail"
	}
	path := strings.TrimSuffix(u.Path, "/")
	low := strings.ToLower(path)
	if low == "" || low == "/" {
		u.Path = "/mail"
	} else if !strings.HasSuffix(low, "/mail") && !strings.HasSuffix(low, "/api/mail") {
		u.Path = path + "/mail"
	} else {
		u.Path = path
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func fromDisplayName(from string) string {
	from = strings.TrimSpace(from)
	if i := strings.Index(from, "<"); i > 0 {
		return strings.Trim(strings.TrimSpace(from[:i]), `"'`)
	}
	return ""
}

// sendMail：587/25 走 STARTTLS；465 走隐式 TLS。
func sendMail(addr, host string, port int, auth smtp.Auth, from string, to []string, msg []byte) error {
	if port == 465 {
		dialer := &net.Dialer{Timeout: 15 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return err
		}
		defer conn.Close()
		c, err := smtp.NewClient(conn, host)
		if err != nil {
			return err
		}
		defer c.Close()
		if auth != nil {
			if err := c.Auth(auth); err != nil {
				return err
			}
		}
		if err := c.Mail(from); err != nil {
			return err
		}
		for _, rcpt := range to {
			if err := c.Rcpt(rcpt); err != nil {
				return err
			}
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write(msg); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		return c.Quit()
	}
	return smtp.SendMail(addr, auth, from, to, msg)
}
