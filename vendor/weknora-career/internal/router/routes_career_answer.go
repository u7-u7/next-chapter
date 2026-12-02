package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerAnswerRoutes(r *gin.RouterGroup, h *handler.CareerAnswerHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	pairs := r.Group("/career/evaluation/answer-pairs", g.Viewer())
	pairs.GET("/models", h.EvaluationModels)
	pairs.GET("/:run_id/cases/:case_id", h.LatestEvaluationPair)
	pairs.POST("/:run_id/cases/:case_id", h.IssueEvaluationPair)
	q := r.Group("/career/knowledge/answers", g.Viewer())
	q.GET("/capabilities", h.Capabilities)
	q.POST("", h.Issue)
	q.GET("", h.Recent)
	q.GET("/:answer_id", h.View)
	q.POST("/:answer_id/confirm", h.Send)
	q.POST("/:answer_id/cancel", h.Cancel)
	q.DELETE("/:answer_id", h.Delete)
}
