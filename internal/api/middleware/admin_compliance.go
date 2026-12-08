package middleware

import (
	"net/http"
	"strings"

	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

// AdminComplianceRequired 未确认合规声明时阻断支付/交易相关 Admin API。
// go-api 当前为单一 Admin 角色，一律返回 compliance_required（前端弹窗）。
func AdminComplianceRequired(svc *service.ComplianceService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil || svc.IsAcknowledged() {
			c.Next()
			return
		}
		if !adminComplianceProtected(c.Request.Method, c.FullPath(), c.Request.URL.Path) {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "compliance_required"})
	}
}

func adminComplianceProtected(method, fullPath, rawPath string) bool {
	p := fullPath
	if p == "" {
		p = rawPath
	}
	p = strings.TrimPrefix(p, "/api/v1/admin")
	if p == "" {
		p = "/"
	}
	// 合规自身、登录后改密、运维只读、在线更新不拦
	if strings.HasPrefix(p, "/compliance") {
		return false
	}
	if p == "/me/password" {
		return false
	}
	if strings.HasPrefix(p, "/ops/") || strings.HasPrefix(p, "/update/") {
		return false
	}
	if p == "/platform-settings" && method == http.MethodGet {
		return false
	}
	if strings.HasPrefix(p, "/platform-settings/runtime") && method == http.MethodGet {
		return false
	}

	switch {
	case strings.HasPrefix(p, "/users"),
		strings.HasPrefix(p, "/accounts"),
		strings.HasPrefix(p, "/pay-codes"),
		strings.HasPrefix(p, "/orders"),
		strings.HasPrefix(p, "/orphans"),
		strings.HasPrefix(p, "/notify-jobs"),
		strings.HasPrefix(p, "/exports/"),
		strings.HasPrefix(p, "/platform-settings"):
		return true
	default:
		return false
	}
}
