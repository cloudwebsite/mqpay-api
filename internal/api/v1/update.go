package v1

import (
	"errors"
	"net/http"

	"mqpay/api/internal/pkg/updater"
	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type UpdateHandler struct {
	svc *service.UpdateService
}

func NewUpdateHandler(svc *service.UpdateService) *UpdateHandler {
	return &UpdateHandler{svc: svc}
}

func (h *UpdateHandler) Status(c *gin.Context) {
	c.JSON(http.StatusOK, h.svc.Snapshot(c.Request.Context()))
}

func (h *UpdateHandler) Check(c *gin.Context) {
	res, err := h.svc.Check(c.Request.Context())
	if err != nil {
		if errors.Is(err, service.ErrUpdateBusy) {
			c.JSON(http.StatusConflict, gin.H{"error": "busy", "message": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "check_failed", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *UpdateHandler) Apply(c *gin.Context) {
	if err := h.svc.Apply(c.Request.Context()); err != nil {
		if errors.Is(err, service.ErrUpdateBusy) {
			c.JSON(http.StatusConflict, gin.H{"error": "busy", "message": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "apply_failed", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, h.svc.Snapshot(c.Request.Context()))
}

func (h *UpdateHandler) Rollback(c *gin.Context) {
	if err := h.svc.Rollback(c.Request.Context()); err != nil {
		if errors.Is(err, service.ErrUpdateBusy) {
			c.JSON(http.StatusConflict, gin.H{"error": "busy", "message": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "rollback_failed", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, h.svc.Snapshot(c.Request.Context()))
}

func (h *UpdateHandler) GetSourceConfig(c *gin.Context) {
	c.JSON(http.StatusOK, h.svc.GetSourceConfig())
}

func (h *UpdateHandler) PutSourceConfig(c *gin.Context) {
	var req updater.SourceConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	cfg, err := h.svc.SaveSourceConfig(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "save_failed", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, cfg)
}
