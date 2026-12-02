package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func RegisterCareerApplicationRoutes(r *gin.RouterGroup, h *handler.CareerApplicationHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	a := r.Group("/career/applications", g.Viewer())
	a.GET("", h.List)
	a.POST("", h.Create)
	a.GET("/:application_id", h.Get)
	a.PUT("/:application_id", h.Update)
	a.DELETE("/:application_id", h.Delete)
	a.GET("/:application_id/items", h.ListItems)
	a.POST("/:application_id/items", h.CreateItem)
	a.GET("/:application_id/items/:item_id", h.GetItem)
	a.PUT("/:application_id/items/:item_id", h.UpdateItem)
	a.DELETE("/:application_id/items/:item_id", h.DeleteItem)
	a.GET("/:application_id/history", h.History)
}
