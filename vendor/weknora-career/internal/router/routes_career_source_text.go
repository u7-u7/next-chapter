package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerSourceTextRoutes(r *gin.RouterGroup, h *handler.CareerSourceTextHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	r.Group("/career", g.Viewer()).GET("/extractions/:run_id/text.docx", h.DOCX)
}
