package handler

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerExtractionHandler struct {
	service interfaces.CareerExtractionService
}

func NewCareerExtractionHandler(service interfaces.CareerExtractionService) *CareerExtractionHandler {
	return &CareerExtractionHandler{service: service}
}
func (h *CareerExtractionHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	value, err := h.service.Capabilities(c.Request.Context())
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerExtractionHandler) Start(c *gin.Context) {
	careerSourceHeaders(c)
	var input types.CareerExtractionWrite
	if !careerExtractionDecode(c, &input, []string{"idempotency_key"}) {
		return
	}
	value, err := h.service.StartForKind(c.Request.Context(), careerRouteKind(c), c.Param("id"), c.Param("version_id"), input)
	careerReply(c, http.StatusAccepted, value, err)
}
func (h *CareerExtractionHandler) Retry(c *gin.Context) {
	careerSourceHeaders(c)
	var input types.CareerExtractionWrite
	if !careerExtractionDecode(c, &input, []string{"idempotency_key"}) {
		return
	}
	value, err := h.service.Retry(c.Request.Context(), c.Param("run_id"), input)
	careerReply(c, http.StatusAccepted, value, err)
}
func (h *CareerExtractionHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	value, err := h.service.Get(c.Request.Context(), c.Param("run_id"))
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerExtractionHandler) Output(c *gin.Context) {
	careerSourceHeaders(c)
	value, err := h.service.Output(c.Request.Context(), c.Param("run_id"))
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerExtractionHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	var input struct{}
	if !careerExtractionDecode(c, &input, []string{}) {
		return
	}
	value, err := h.service.Cancel(c.Request.Context(), c.Param("run_id"))
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerExtractionHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, err := careerIntegerQuery(c, "limit", 20)
	if err != nil {
		careerError(c, err)
		return
	}
	offset, err := careerIntegerQuery(c, "offset", 0)
	if err != nil {
		careerError(c, err)
		return
	}
	rows, total, err := h.service.ListForKind(c.Request.Context(), careerRouteKind(c), c.Param("id"), c.Param("version_id"), int(limit), int(offset))
	if err != nil {
		careerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}

func careerExtractionDecode(c *gin.Context, target any, keys []string) bool {
	if !applicationQuery(c) {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return false
	}
	raw, ok := structureDecode(c, target, 1024)
	if !ok {
		return false
	}
	if !applicationShape(raw, keys, keys, nil, nil) {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return false
	}
	return true
}
