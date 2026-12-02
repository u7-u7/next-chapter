package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerExtractionRoutes(r *gin.RouterGroup, h *handler.CareerExtractionHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/extraction-capabilities", h.Capabilities)
	career.POST("/resumes/:id/versions/:version_id/extractions", h.Start)
	career.GET("/resumes/:id/versions/:version_id/extractions", h.List)
	career.POST("/jobs/:id/versions/:version_id/extractions", h.Start)
	career.GET("/jobs/:id/versions/:version_id/extractions", h.List)
	career.GET("/extractions/:run_id", h.Get)
	career.GET("/extractions/:run_id/output", h.Output)
	career.POST("/extractions/:run_id/cancel", h.Cancel)
	career.POST("/extractions/:run_id/retry", h.Retry)
}
