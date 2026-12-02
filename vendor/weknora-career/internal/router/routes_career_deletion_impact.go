package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerDeletionImpactRoutes(r *gin.RouterGroup, h *handler.CareerDeletionImpactHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	p := r.Group("/career/deletion-impact-previews", g.Viewer())
	p.POST("", h.Preview)
	p.GET("/:preview_id", h.GetPreview)
	p.POST("/:preview_id/apply", h.Apply)
}
func RegisterCareerInterviewContextHistoryRoutes(r *gin.RouterGroup, h *handler.CareerInterviewContextHistoryHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	r.Group("/career", g.Viewer()).GET("/interviews/:session_id/generation-history", h.List)
}
