package v1

import (
	"net/http"

	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

// PublicAlipayNotifyHandler 平台当面付异步通知。
type PublicAlipayNotifyHandler struct {
	recharge *service.RechargeService
}

func NewPublicAlipayNotifyHandler(recharge *service.RechargeService) *PublicAlipayNotifyHandler {
	return &PublicAlipayNotifyHandler{recharge: recharge}
}

// Notify POST /api/v1/public/alipay/notify
// 成功须返回纯文本 success（支付宝约定）。
func (h *PublicAlipayNotifyHandler) Notify(c *gin.Context) {
	_ = c.Request.ParseForm()
	form := map[string]string{}
	for k, vs := range c.Request.PostForm {
		if len(vs) > 0 {
			form[k] = vs[0]
		}
	}
	// 兼容 query
	for k, vs := range c.Request.URL.Query() {
		if _, ok := form[k]; ok {
			continue
		}
		if len(vs) > 0 {
			form[k] = vs[0]
		}
	}
	if err := h.recharge.HandleAlipayNotify(c.Request.Context(), form); err != nil {
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}
