package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerGenerationHistoryRoutes(r *gin.RouterGroup, h *handler.CareerGenerationHistoryHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	r.Group("/career", g.Viewer()).GET("/resume-compositions/:composition_id/generations", h.List)
}
