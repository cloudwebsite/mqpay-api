package turnstile

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const siteVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

type verifyResp struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
}

// Verify 向 Cloudflare 二次校验 Turnstile token。
// secret 或 token 为空时返回 error（由调用方决定是否跳过未配置场景）。
func Verify(ctx context.Context, secret, token, remoteIP string) error {
	secret = strings.TrimSpace(secret)
	token = strings.TrimSpace(token)
	if secret == "" {
		return fmt.Errorf("turnstile not configured")
	}
	if token == "" {
		return fmt.Errorf("missing turnstile token")
	}

	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	if ip := strings.TrimSpace(remoteIP); ip != "" {
		form.Set("remoteip", ip)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, siteVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	cli := &http.Client{Timeout: 5 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("turnstile request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("turnstile http %d", resp.StatusCode)
	}
	var out verifyResp
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("turnstile json: %w", err)
	}
	if !out.Success {
		if len(out.ErrorCodes) > 0 {
			return fmt.Errorf("turnstile fail: %s", strings.Join(out.ErrorCodes, ","))
		}
		return fmt.Errorf("turnstile fail")
	}
	return nil
}
