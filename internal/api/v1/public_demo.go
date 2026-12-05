package v1

import (
	"net/http"

	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type PublicDemoHandler struct {
	recharge *service.RechargeService
}

func NewPublicDemoHandler(recharge *service.RechargeService) *PublicDemoHandler {
	return &PublicDemoHandler{recharge: recharge}
}

func (h *PublicDemoHandler) Status(c *gin.Context) {
	configured, warning, err := h.recharge.PublicDemoStatus(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"configured": configured,
		"min_cents":  service.MinRechargeCents,
		"max_cents":  service.MaxRechargeCents,
		"warning":    warning,
	})
}

type publicDemoReq struct {
	AmountCents int    `json:"amount_cents" binding:"required"`
	Channel     string `json:"channel" binding:"required"`
}

func (h *PublicDemoHandler) Create(c *gin.Context) {
	var req publicDemoReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	res, err := h.recharge.CreatePublicDemo(c.Request.Context(), req.AmountCents, req.Channel)
	if err != nil {
		mapOrderErr(c, err)
		return
	}
	view := buildPayOrderView(res.Order, res.PayCode, payOrderOpts{
		PayPage: res.PayPagePath,
		Warning: "演示支付金额不会退回。",
	})
	c.JSON(http.StatusOK, view)
}

func (h *PublicDemoHandler) Get(c *gin.Context) {
	oid, err := parseID(c.Param("order_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_id"})
		return
	}
	o, code, err := h.recharge.GetPublicDemo(c.Request.Context(), oid)
	if err != nil {
		mapConsoleErr(c, err)
		return
	}
	view := buildPayOrderView(o, code, payOrderOpts{
		Warning:         "演示支付金额不会退回。",
		OnlyPendingCode: true,
	})
	c.JSON(http.StatusOK, view)
}

// Page 兼容旧链接：/demo/:id → /checkout/:id
func (h *PublicDemoHandler) Page(c *gin.Context) {
	id := c.Param("order_id")
	c.Redirect(http.StatusFound, "/checkout/"+id)
}