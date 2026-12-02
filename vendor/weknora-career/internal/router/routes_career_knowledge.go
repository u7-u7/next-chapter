package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerKnowledgeRoutes(r *gin.RouterGroup, h *handler.CareerKnowledgeHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	k := r.Group("/career/knowledge", g.Viewer())
	k.GET("/capabilities", h.Capabilities)
	k.GET("/sources", h.Sources)
	k.POST("/sources", h.Publish)
	k.GET("/sources/:policy_id", h.Source)
	k.DELETE("/sources/:policy_id", h.Revoke)
	k.POST("/search", h.Search)
}
