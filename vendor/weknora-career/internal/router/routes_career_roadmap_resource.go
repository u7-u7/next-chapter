package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerRoadmapResourceRoutes(r *gin.RouterGroup, h *handler.CareerRoadmapResourceHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	group := r.Group("/career/roadmaps", g.Viewer())
	group.GET("/:roadmap_id/resource-check-capabilities", h.Capabilities)
	group.POST("/:roadmap_id/resource-checks", h.Check)
}
