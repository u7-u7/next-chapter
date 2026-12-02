package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerMatchRoutes(r *gin.RouterGroup, h *handler.CareerMatchHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.POST("/matches", h.Create)
	career.GET("/matches", h.List)
	career.GET("/matches/:match_id", h.Get)
	career.PUT("/matches/:match_id", h.Review)
	career.GET("/matches/:match_id/revisions", h.Revisions)
	career.DELETE("/matches/:match_id", h.Delete)
}
