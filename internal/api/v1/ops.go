package v1

import (
	"net/http"
	"time"

	"mqpay/api/ent/merchantnotifyjob"
	"mqpay/api/ent/order"
	"mqpay/api/ent/paymentorphan"
	"mqpay/api/internal/db"
	"mqpay/api/internal/service"

	"github.com/gin-gonic/gin"
)

type OpsHandler struct {
	db *db.Client
}

func NewOpsHandler(db *db.Client) *OpsHandler {
	return &OpsHandler{db: db}
}

// Summary Admin 运维概览（匹配/孤儿/回调失败）。
func (h *OpsHandler) Summary(c *gin.Context) {
	ctx := c.Request.Context()
	since := time.Now().Add(-24 * time.Hour)
	paid24, _ := h.db.Ent().Order.Query().
		Where(order.StatusEQ("paid"), order.PaidAtGTE(since)).
		Count(ctx)
	orphanOpen, _ := h.db.Ent().PaymentOrphan.Query().
		Where(paymentorphan.StatusEQ("open")).
		Count(ctx)
	notifyPending, _ := h.db.Ent().MerchantNotifyJob.Query().
		Where(merchantnotifyjob.StatusEQ("pending")).
		Count(ctx)
	notifyFailed, _ := h.db.Ent().MerchantNotifyJob.Query().
		Where(merchantnotifyjob.StatusEQ("failed")).
		Count(ctx)
		c.JSON(http.StatusOK, gin.H{
			"paid_orders_24h":      paid24,
			"open_orphans":         orphanOpen,
			"notify_pending":       notifyPending,
			"notify_failed":        notifyFailed,
			"heartbeat_miss_limit": service.AppHeartbeatMissLimit,
			"online_window_sec":    int(service.AppOnlineWindow.Seconds()),
			"degraded_window_sec":  int(service.AppDegradedWindow.Seconds()),
			"generated_at":         time.Now().Format(time.RFC3339),
		})
	}
