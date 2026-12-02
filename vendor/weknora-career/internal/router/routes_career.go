package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterCareerRoutes inherits Auth and the default-deny API-key gate.
// Viewer membership is sufficient; service/repository separately enforce
// personal tenant+web_user ownership even when optional RBAC is disabled.
func RegisterCareerRoutes(r *gin.RouterGroup, h *handler.CareerHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	career := r.Group("/career", g.Viewer())
	career.GET("/capabilities", h.Capabilities)
	career.GET("/profile", h.GetProfile)
	career.PUT("/profile", h.PutProfile)
	career.GET("/goals", h.ListGoals)
	career.POST("/goals", h.CreateGoal)
	career.PUT("/goals/:id", h.UpdateGoal)
	career.DELETE("/goals/:id", h.DeleteGoal)
	career.GET("/dashboard", h.Dashboard)
}
