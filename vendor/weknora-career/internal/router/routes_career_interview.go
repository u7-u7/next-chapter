package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerInterviewRoutes(r *gin.RouterGroup, h *handler.CareerInterviewHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	s := r.Group("/career/interviews", g.Viewer())
	s.POST("", h.Create)
	s.GET("", h.List)
	s.GET("/:session_id", h.Get)
	s.POST("/:session_id/answers", h.Answer)
	s.POST("/:session_id/end", h.End)
	s.POST("/:session_id/cancel", h.Cancel)
	s.DELETE("/:session_id", h.Delete)
}
