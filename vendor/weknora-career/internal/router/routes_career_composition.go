package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerCompositionRoutes(r *gin.RouterGroup, h *handler.CareerCompositionHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.POST("/resume-compositions", h.Create)
	career.GET("/resume-compositions", h.List)
	career.GET("/resume-compositions/:composition_id", h.Get)
	career.GET("/resume-compositions/:composition_id/revisions", h.Revisions)
	career.PUT("/resume-compositions/:composition_id", h.Review)
	career.DELETE("/resume-compositions/:composition_id", h.Delete)
}
