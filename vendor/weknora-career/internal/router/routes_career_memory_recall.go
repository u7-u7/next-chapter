package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerMemoryRecallRoutes(r *gin.RouterGroup, h *handler.CareerMemoryRecallHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	group := r.Group("/career/memory-recalls", g.Viewer())
	group.GET("/capabilities", h.Capabilities)
	group.GET("", h.Recent)
	group.POST("/intents", h.Issue)
	group.GET("/:recall_id", h.Result)
	group.POST("/:recall_id/send", h.Send)
	group.DELETE("/:recall_id", h.Delete)
}
