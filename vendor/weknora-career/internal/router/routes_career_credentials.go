package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerCredentialRoutes(r *gin.RouterGroup, h *handler.CareerCredentialHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	p := r.Group("/career/model-credentials", g.Viewer())
	p.GET("", h.Get)
	p.PUT("/:model_id", h.Put)
}
