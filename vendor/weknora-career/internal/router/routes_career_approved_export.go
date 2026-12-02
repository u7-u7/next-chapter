package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerApprovedExportRoutes(r *gin.RouterGroup, h *handler.CareerApprovedExportHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/approved-versions/:approved_id/export.docx", h.DOCX)
	career.GET("/approved-versions/:approved_id/export.pdf", h.PDF)
	career.GET("/approved-versions/:approved_id/text-preview", h.TextPreview)
}
