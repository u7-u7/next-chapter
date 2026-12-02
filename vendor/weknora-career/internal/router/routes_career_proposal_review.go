package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerProposalReviewRoutes(r *gin.RouterGroup, h *handler.CareerProposalReviewHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/composition-generations/:run_id/review", h.Review)
	career.PUT("/composition-generations/:run_id/review", h.SaveReview)
	career.POST("/composition-generations/:run_id/approved-versions", h.Approve)
	career.GET("/approved-versions/:approved_id", h.Approved)
	career.GET("/resume-compositions/:composition_id/approved-versions", h.ListApproved)
}
