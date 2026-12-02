package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerEvaluationRoutes(r *gin.RouterGroup, h *handler.CareerEvaluationHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	group := r.Group("/career/evaluation/datasets", g.Viewer())
	group.POST("", h.Create)
	group.GET("", h.List)
	group.GET("/:dataset_id", h.Get)
	group.PUT("/:dataset_id", h.Edit)
	group.DELETE("/:dataset_id", h.Delete)
	group.GET("/:dataset_id/revisions", h.Revisions)
	group.POST("/:dataset_id/observations", h.ImportObservation)
	group.GET("/:dataset_id/observations", h.ListObservations)
	group.GET("/:dataset_id/observations/:observation_id", h.GetObservation)
	group.GET("/:dataset_id/paired-replay/:native_id/:openviking_id", h.GetPairedReplay)
	group.DELETE("/:dataset_id/observations/:observation_id", h.DeleteObservation)
}
