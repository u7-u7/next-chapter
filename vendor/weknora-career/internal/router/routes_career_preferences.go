package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerPreferencesRoutes(r *gin.RouterGroup, h *handler.CareerPreferencesHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	p := r.Group("/career/preferences", g.Viewer())
	p.GET("", h.Get)
	p.PUT("", h.Put)
}
