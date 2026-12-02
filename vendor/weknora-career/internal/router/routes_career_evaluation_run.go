package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerEvaluationRunRoutes(r *gin.RouterGroup, h *handler.CareerEvaluationRunHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	runs := r.Group("/career/evaluation/runs", g.Viewer())
	runs.GET("/capabilities", h.Capabilities)
	runs.GET("/:run_id", h.Get)
	runs.GET("/:run_id/cases/:case_id/answer-inputs", h.AnswerInputs)
	runs.POST("/:run_id/confirm", h.Confirm)
	runs.POST("/:run_id/cancel", h.Cancel)
	datasets := r.Group("/career/evaluation/datasets", g.Viewer())
	datasets.POST("/:dataset_id/runs", h.Issue)
	datasets.GET("/:dataset_id/runs", h.List)
}
