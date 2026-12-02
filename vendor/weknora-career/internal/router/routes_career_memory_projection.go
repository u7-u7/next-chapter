package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerProjectionRoutes(r *gin.RouterGroup, h *handler.CareerProjectionHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	group := r.Group("/career/memory-projections", g.Viewer())
	group.GET("/capabilities", h.Capabilities)
	group.POST("/intents", h.Issue)
	group.POST("/intents/:intent_id/confirm", h.Confirm)
	group.GET("", h.List)
	group.GET("/:projection_id", h.Get)
	group.POST("/:projection_id/revoke", h.Revoke)
}
