package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// No API-key allowlist is added: private source routes inherit native default deny.
func RegisterCareerDocumentRoutes(r *gin.RouterGroup, h *handler.CareerDocumentHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/resumes", h.List)
	career.POST("/resumes", h.UploadResume)
	career.GET("/resumes/:id", h.Get)
	career.DELETE("/resumes/:id", h.Delete)
	career.POST("/resumes/:id/versions", h.UploadResume)
	career.GET("/resumes/:id/versions/:version_id/download", h.Download)
	career.GET("/jobs", h.List)
	career.POST("/jobs", h.WriteJob)
	career.POST("/jobs/files", h.UploadJobFile)
	career.POST("/jobs/:id/file-versions", h.UploadJobFile)
	career.GET("/jobs/:id/versions/:version_id/download", h.Download)
	career.GET("/jobs/:id", h.Get)
	career.PUT("/jobs/:id", h.WriteJob)
	career.DELETE("/jobs/:id", h.Delete)
}
