package v1

import (
	"errors"
	"net/http"

	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type InstallHandler struct {
	svc *service.InstallService
}

func NewInstallHandler(svc *service.InstallService) *InstallHandler {
	return &InstallHandler{svc: svc}
}

func (h *InstallHandler) Status(c *gin.Context) {
	st, err := h.svc.Status(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, st)
}

func (h *InstallHandler) Test(c *gin.Context) {
	var in service.InstallInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	res, err := h.svc.TestConnection(c.Request.Context(), in)
	if err != nil {
		if errors.Is(err, service.ErrConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": "already_installed"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *InstallHandler) Perform(c *gin.Context) {
	var in service.InstallInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	res, err := h.svc.Perform(c.Request.Context(), in)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrConflict):
			c.JSON(http.StatusConflict, gin.H{"error": "already_installed"})
		case errors.Is(err, service.ErrInvalid):
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_input", "message": err.Error()})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "install_failed", "message": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, res)
}
