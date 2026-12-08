package v1

import (
	"net/http"

	"mqpay/api/internal/db"
	"mqpay/api/internal/version"

	"github.com/gin-gonic/gin"
)

type HealthHandler struct {
	db *db.Client
}

func NewHealthHandler(db *db.Client) *HealthHandler {
	return &HealthHandler{db: db}
}

func (h *HealthHandler) Health(c *gin.Context) {
	dbOK := false
	if h.db != nil && h.db.DB() != nil {
		if err := h.db.DB().Ping(); err == nil {
			dbOK = true
		}
	}
	status := http.StatusOK
	if !dbOK {
		status = http.StatusServiceUnavailable
	}
	driver := ""
	if h.db != nil {
		driver = h.db.Driver()
	}
	c.JSON(status, gin.H{
		"ok":         dbOK,
		"db_driver":  driver,
		"version":    version.Version,
		"commit":     version.Commit,
		"build_time": version.BuildTime,
	})
}

func (h *HealthHandler) Version(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"version":    version.Version,
		"commit":     version.Commit,
		"build_time": version.BuildTime,
	})
}
