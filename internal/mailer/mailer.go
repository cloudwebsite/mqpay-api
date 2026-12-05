package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"

	"mqpay/api/internal/logger"
	"mqpay/api/internal/runtimeconfig"
)

type Mailer struct {
	rt  *runtimeconfig.RuntimeConfig
	log *logger.Logger
}

type SendResult struct {
	// DevPrint=true 表示未真正发信，仅写入服务端日志（本地/调试）
	DevPrint bool
}

func NewMailer(rt *runtimeconfig.RuntimeConfig, log *logger.Logger) *Mailer {
	return &Mailer{rt: rt, log: log}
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
			return SendResult{DevPrint: true}, nil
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
	if strings.TrimSpace(smtpCfg.User) != "" {
		auth = smtp.PlainAuth("", smtpCfg.User, smtpCfg.Password, host)
	}

	if err := sendMail(addr, host, port, auth, from, []string{to}, []byte(msg)); err != nil {
		m.log.Error(ctx, "smtp send failed", "addr", addr, "to", to, "err", err)
		return SendResult{}, fmt.Errorf("smtp send: %w", err)
	}
	return SendResult{}, nil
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
