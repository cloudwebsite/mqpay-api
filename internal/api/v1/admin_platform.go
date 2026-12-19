package v1

import (
	"net/http"

	"mqpay/api/internal/runtimeconfig"
	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type AdminPlatformHandler struct {
	platform *service.PlatformService
	rt       *runtimeconfig.RuntimeConfig
}

func NewAdminPlatformHandler(platform *service.PlatformService, rt *runtimeconfig.RuntimeConfig) *AdminPlatformHandler {
	return &AdminPlatformHandler{platform: platform, rt: rt}
}

func (h *AdminPlatformHandler) GetSettings(c *gin.Context) {
	view, err := h.platform.GetSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"pay_user_id":    view.PayUserID,
		"pay_user_email": view.PayUserEmail,
		"pay_user_phone": view.PayUserPhone,
		"pay_user_ok":    view.PayUserOK,
		"hint":           "指定一个商户作为平台收款方。merchant 模式走该商户个人码；alipay 模式走当面付（凭据在「运行时配置 / 平台收款」）。",
		"pay_mode":       h.rt.PlatformPayMode(),
		"alipay_ready":   h.rt.PlatformAlipayReady(),
	})
}

type setPlatformPayUserReq struct {
	UserID string `json:"user_id"`
}

func (h *AdminPlatformHandler) GetMatchRules(c *gin.Context) {
	rules, err := h.platform.GetAppMatchRules(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
		c.JSON(http.StatusOK, gin.H{
			"rules": rules,
			"hint":  "v5 以 templates（包名→官方标题→正文）为主匹配，含支付宝店员通；忽略词勿用裸「提现/账单/活动」。推送 title 必填。旧规则（version<5 / 无 templates / 裸忽略词）读取时会自动重置为默认。",
		})
}

func (h *AdminPlatformHandler) SetMatchRules(c *gin.Context) {
	var req service.AppMatchRules
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	rules, err := h.platform.SetAppMatchRules(c.Request.Context(), req)
	if err != nil {
		mapConsoleErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "rules": rules})
}

func (h *AdminPlatformHandler) ResetMatchRules(c *gin.Context) {
	rules, err := h.platform.ResetAppMatchRules(c.Request.Context())
	if err != nil {
		mapConsoleErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "rules": rules})
}

func (h *AdminPlatformHandler) GetRuntimeConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"config": h.rt.View(),
		"hint":   "SMTP / 支付公网地址 / 后台路径 / 验证码与默认费率可在此修改；保存后立即热加载，无需重启。改后台路径后请用新地址打开。",
	})
}

func (h *AdminPlatformHandler) SetRuntimeConfig(c *gin.Context) {
	var patch runtimeconfig.RuntimeConfigPatch
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	view, err := h.rt.Update(c.Request.Context(), patch)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_config", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "config": view})
}

func (h *AdminPlatformHandler) ReloadRuntimeConfig(c *gin.Context) {
	if err := h.rt.Reload(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "config": h.rt.View()})
}

func (h *AdminPlatformHandler) SetPayUser(c *gin.Context) {
	var req setPlatformPayUserReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_body"})
		return
	}
	var uid int64
	if req.UserID != "" {
		id, err := parseID(req.UserID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_user_id"})
			return
		}
		uid = id
	}
	if err := h.platform.SetPlatformPayUserID(c.Request.Context(), uid); err != nil {
		mapConsoleErr(c, err)
		return
	}
	view, err := h.platform.GetSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": true, "pay_user_id": req.UserID})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":             true,
		"pay_user_id":    view.PayUserID,
		"pay_user_email": view.PayUserEmail,
		"pay_user_phone": view.PayUserPhone,
		"pay_user_ok":    view.PayUserOK,
	})
}
