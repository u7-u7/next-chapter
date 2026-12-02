package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerVectorQueryRoutes(r *gin.RouterGroup, h *handler.CareerVectorQueryHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	q := r.Group("/career/knowledge/queries", g.Viewer())
	q.GET("/capabilities", h.Capabilities)
	q.POST("", h.Issue)
	q.GET("", h.Recent)
	q.GET("/:query_id", h.View)
	q.POST("/:query_id/confirm", h.Send)
	q.GET("/:query_id/results", h.Result)
	r.Group("/career/knowledge/embedding", g.Viewer()).GET("/sources/:policy_id/progress", h.Progress)
}
