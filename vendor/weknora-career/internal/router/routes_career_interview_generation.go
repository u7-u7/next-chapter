package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerInterviewGenerationRoutes(r *gin.RouterGroup, h *handler.CareerInterviewGenerationHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/interview-generation-capabilities", h.Capabilities)
	career.POST("/interviews/:session_id/generation-intents", h.Issue)
	career.GET("/interviews/:session_id/generation-intents/:intent_id/run", h.GetRunByIntent)
	career.GET("/interview-generation-intents/:intent_id", h.GetIntent)
	career.POST("/interview-generation-intents/:intent_id/confirm", h.Confirm)
	career.GET("/interview-generations/:run_id", h.GetRun)
	career.GET("/interview-generations/:run_id/output", h.Output)
	career.POST("/interview-generations/:run_id/cancel", h.Cancel)
	career.GET("/interviews/:session_id/generations", h.ListRuns)
}
