package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerRoadmapRoutes(r *gin.RouterGroup, h *handler.CareerRoadmapHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	group := r.Group("/career/roadmaps", g.Viewer())
	group.POST("", h.Create)
	group.GET("", h.List)
	group.GET("/:roadmap_id", h.Get)
	group.GET("/:roadmap_id/revisions", h.Revisions)
	group.PUT("/:roadmap_id", h.Edit)
	group.POST("/:roadmap_id/reschedule-preview", h.Preview)
	group.POST("/:roadmap_id/reschedules", h.Reschedule)
	group.POST("/:roadmap_id/checkins", h.Checkin)
	group.POST("/:roadmap_id/checkins/:checkin_id/revoke", h.Revoke)
	group.DELETE("/:roadmap_id", h.Delete)
}
