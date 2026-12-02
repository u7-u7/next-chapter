package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerStructureRoutes(r *gin.RouterGroup, h *handler.CareerStructureHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.POST("/resumes/:id/versions/:version_id/diagnosis", h.DiagnoseResume)
	career.POST("/resumes/:id/versions/:version_id/structures", h.GenerateResume)
	career.GET("/resumes/:id/versions/:version_id/structures", h.ListResumes)
	career.POST("/jobs/:id/versions/:version_id/structures", h.GenerateJob)
	career.GET("/jobs/:id/versions/:version_id/structures", h.ListJobs)
	career.GET("/structures/:structure_id", h.Get)
	career.PUT("/structures/:structure_id", h.Review)
	career.GET("/structures/:structure_id/revisions", h.Revisions)
}
