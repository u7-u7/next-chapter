package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerDiagnosisRoutes(r *gin.RouterGroup, h *handler.CareerDiagnosisHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/diagnosis-capabilities", h.Capabilities)
	career.POST("/resumes/:id/versions/:version_id/model-diagnoses", h.Create)
	career.GET("/resumes/:id/versions/:version_id/model-diagnoses", h.List)
	career.GET("/model-diagnoses/:report_id", h.Get)
	career.POST("/model-diagnoses/:report_id/calls/:call_id/intents", h.Issue)
	career.GET("/diagnosis-intents/:intent_id", h.Intent)
	career.POST("/diagnosis-intents/:intent_id/confirm", h.Confirm)
	career.POST("/model-diagnoses/:report_id/cancel", h.Cancel)
	career.GET("/model-diagnoses/:report_id/findings", h.Findings)
	career.GET("/model-diagnoses/:report_id/review", h.GetReview)
	career.PUT("/model-diagnoses/:report_id/review", h.Review)
}
