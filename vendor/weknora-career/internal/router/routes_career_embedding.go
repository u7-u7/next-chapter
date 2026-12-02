package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerEmbeddingRoutes(r *gin.RouterGroup, h *handler.CareerEmbeddingHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	e := r.Group("/career/knowledge/embedding", g.Viewer())
	e.GET("/capabilities", h.Capabilities)
	e.POST("/intents", h.Issue)
	e.GET("/intents/:intent_id", h.Intent)
	e.POST("/intents/:intent_id/confirm", h.Send)
	e.GET("/runs/:run_id", h.Run)
}
