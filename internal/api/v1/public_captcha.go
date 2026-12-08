package v1

import (
	"net/http"
	"strings"

	"mqpay/api/internal/runtimeconfig"

	"github.com/gin-gonic/gin"
)

// PublicCaptchaHandler 公开人机验证配置（Turnstile Site Key，不含 Secret）。
type PublicCaptchaHandler struct {
	rt *runtimeconfig.RuntimeConfig
}

func NewPublicCaptchaHandler(rt *runtimeconfig.RuntimeConfig) *PublicCaptchaHandler {
	return &PublicCaptchaHandler{rt: rt}
}

// Get GET /api/v1/public/captcha
func (h *PublicCaptchaHandler) Get(c *gin.Context) {
	t := h.rt.Turnstile()
	siteKey := strings.TrimSpace(t.SiteKey)
	enabled := h.rt.TurnstileEnabled()
	c.JSON(http.StatusOK, gin.H{
		"enabled":          enabled,
		"site_key":         siteKey,
		"provider":         "turnstile",
		"register_enabled": h.rt.RegisterEnabled(),
	})
}

// GetLegacyGeetest 兼容旧前端：captcha_id 映射为 site_key。
func (h *PublicCaptchaHandler) GetLegacyGeetest(c *gin.Context) {
	t := h.rt.Turnstile()
	siteKey := strings.TrimSpace(t.SiteKey)
	enabled := h.rt.TurnstileEnabled()
	c.JSON(http.StatusOK, gin.H{
		"enabled":          enabled,
		"captcha_id":       siteKey,
		"site_key":         siteKey,
		"provider":         "turnstile",
		"register_enabled": h.rt.RegisterEnabled(),
	})
}
