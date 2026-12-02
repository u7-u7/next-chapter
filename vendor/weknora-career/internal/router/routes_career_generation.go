package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerGenerationRoutes(r *gin.RouterGroup, h *handler.CareerGenerationConsentHandler, capabilities *handler.CareerGenerationCapabilitiesHandler, g *rbacGuards) {
	career := r.Group("/career", g.Viewer())
	if capabilities != nil {
		career.GET("/generation-capabilities", capabilities.Get)
	}
	if h == nil {
		return
	}
	career.POST("/resume-compositions/:composition_id/generation-intents", h.Issue)
	career.GET("/generation-intents/:intent_id", h.GetIntent)
	career.POST("/generation-intents/:intent_id/confirm", h.Confirm)
	career.GET("/composition-generations/:run_id", h.GetRun)
	career.POST("/composition-generations/:run_id/cancel", h.Cancel)
}
