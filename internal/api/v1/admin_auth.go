package v1

import (
	"errors"
	"net/http"

	"mqpay/api/internal/admin"
	"mqpay/api/internal/api/middleware"
	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type AdminAuthHandler struct {
	auth *service.AdminAuthService
	tm   *admin.TokenManager
}

func NewAdminAuthHandler(auth *service.AdminAuthService, tm *admin.TokenManager) *AdminAuthHandler {
	return &AdminAuthHandler{auth: auth, tm: tm}
}

type adminLoginReq struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *AdminAuthHandler) Login(c *gin.Context) {
	var req adminLoginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	a, err := h.auth.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, service.ErrUnauthorized) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_credentials"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	token, err := h.tm.IssueAccess(a.ID, a.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "token_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"admin": gin.H{
			"id":       strconvID(a.ID),
			"username": a.Username,
			"name":     a.Name,
		},
	})
}

func (h *AdminAuthHandler) SetupStatus(c *gin.Context) {
	needed, err := h.auth.NeedsSetup(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"needed": needed})
}

type adminSetupReq struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Name     string `json:"name"`
}

func (h *AdminAuthHandler) Setup(c *gin.Context) {
	var req adminSetupReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	a, err := h.auth.Setup(c.Request.Context(), service.SetupAdminInput{
		Username: req.Username,
		Password: req.Password,
		Name:     req.Name,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrConflict):
			c.JSON(http.StatusConflict, gin.H{"error": "already_initialized"})
		case errors.Is(err, service.ErrInvalid):
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_credentials", "hint": "username required; password min 8"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		}
		return
	}
	token, err := h.tm.IssueAccess(a.ID, a.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "token_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"admin": gin.H{
			"id":       strconvID(a.ID),
			"username": a.Username,
			"name":     a.Name,
		},
	})
}

type adminChangePasswordReq struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

func (h *AdminAuthHandler) ChangePassword(c *gin.Context) {
	var req adminChangePasswordReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	aidRaw, _ := c.Get(middleware.CtxAdminID)
	aid, _ := aidRaw.(int64)
	if aid == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	err := h.auth.ChangePassword(c.Request.Context(), aid, req.OldPassword, req.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUnauthorized):
			// 400：避免前端把「原密码错误」当成会话失效并清 token
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_old_password"})
		case errors.Is(err, service.ErrInvalid):
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_password", "hint": "new password min 8"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func strconvID(id int64) string {
	return formatInt64(id)
}
