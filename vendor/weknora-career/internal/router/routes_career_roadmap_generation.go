package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerRoadmapGenerationRoutes(r *gin.RouterGroup, h *handler.CareerRoadmapGenerationHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/roadmap-generation-capabilities", h.Capabilities)
	career.POST("/roadmaps/:roadmap_id/generation-intents", h.Issue)
	career.GET("/roadmap-generation-intents/:intent_id", h.GetIntent)
	career.POST("/roadmap-generation-intents/:intent_id/confirm", h.Confirm)
	career.GET("/roadmap-generations/:run_id", h.GetRun)
	career.GET("/roadmap-generations/:run_id/output", h.Output)
	career.POST("/roadmap-generations/:run_id/cancel", h.Cancel)
}
