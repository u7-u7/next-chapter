package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerAgentRoutes(r *gin.RouterGroup, h *handler.CareerAgentHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	q := r.Group("/career/knowledge/research", g.Viewer())
	q.GET("/capabilities", h.Capabilities)
	q.GET("", h.Recent)
	q.POST("", h.Create)
	q.GET("/:research_id", h.View)
	q.POST("/:research_id/preview", h.Preview)
	q.POST("/:research_id/cancel", h.Cancel)
	q.DELETE("/:research_id", h.Delete)
	q.GET("/:research_id/steps/:step_id", h.Step)
	q.POST("/:research_id/steps/:step_id/confirm", h.Send)
	q.POST("/:research_id/steps/:step_id/resume", h.Resume)
}
