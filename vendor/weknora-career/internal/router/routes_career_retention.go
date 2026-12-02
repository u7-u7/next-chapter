package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerRetentionRoutes(r *gin.RouterGroup, h *handler.CareerRetentionHandler, guards *rbacGuards) {
	if h == nil {
		return
	}
	g := r.Group("/career/retention-policy", guards.Viewer())
	g.GET("", h.Get)
	g.PUT("", h.SetDisabled)
	g.POST("/previews", h.Preview)
	g.GET("/previews/:preview_id", h.GetPreview)
	g.POST("/previews/:preview_id/confirm", h.Confirm)
}
