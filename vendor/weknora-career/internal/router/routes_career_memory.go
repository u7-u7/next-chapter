package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerMemoryRoutes(r *gin.RouterGroup, h *handler.CareerMemoryHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	group := r.Group("/career/memories", g.Viewer())
	group.POST("", h.Create)
	group.GET("", h.List)
	group.GET("/:memory_id", h.Get)
	group.GET("/:memory_id/revisions", h.Revisions)
	group.PUT("/:memory_id", h.Edit)
	group.POST("/:memory_id/confirm", h.Confirm)
	group.POST("/:memory_id/reject", h.Reject)
	group.DELETE("/:memory_id", h.Delete)
}
