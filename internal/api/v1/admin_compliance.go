package v1

import (
	"errors"
	"net/http"

	"mqpay/api/internal/api/middleware"
	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type AdminComplianceHandler struct {
	svc *service.ComplianceService
}

func NewAdminComplianceHandler(svc *service.ComplianceService) *AdminComplianceHandler {
	return &AdminComplianceHandler{svc: svc}
}

func (h *AdminComplianceHandler) Status(c *gin.Context) {
	st, err := h.svc.Status(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, st)
}

type acknowledgeReq struct {
	Segment1 string `json:"segment1"`
	Segment2 string `json:"segment2"`
	Segment3 string `json:"segment3"`
}

func (h *AdminComplianceHandler) Acknowledge(c *gin.Context) {
	var req acknowledgeReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	adminID, _ := c.Get(middleware.CtxAdminID)
	username, _ := c.Get(middleware.CtxAdminUsername)
	aid, _ := adminID.(int64)
	uname, _ := username.(string)

	err := h.svc.Acknowledge(c.Request.Context(), service.ComplianceAcknowledgeInput{
		Segment1:  req.Segment1,
		Segment2:  req.Segment2,
		Segment3:  req.Segment3,
		AdminID:   aid,
		Username:  uname,
		ClientIP:  c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
	})
	if err != nil {
		if errors.Is(err, service.ErrComplianceTextMismatch) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "text_mismatch"})
			return
		}
		if errors.Is(err, service.ErrComplianceAlreadyAcknowledged) {
			c.JSON(http.StatusOK, gin.H{"already_acknowledged": true})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"already_acknowledged": false})
}
