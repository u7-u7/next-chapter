package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerRoadmapResourceHandler struct {
	service interfaces.CareerRoadmapResourceService
}

func NewCareerRoadmapResourceHandler(s interfaces.CareerRoadmapResourceService) *CareerRoadmapResourceHandler {
	return &CareerRoadmapResourceHandler{service: s}
}
func roadmapResourceReply(c *gin.Context, v any, err error) {
	switch {
	case errors.Is(err, types.ErrCareerResourceCheckUnavailable):
		err = apperrors.NewServiceUnavailableError("Private resource checking is unavailable").WithDetails(map[string]any{"reason": "resource_check_unavailable"})
	case errors.Is(err, types.ErrCareerResourceCheckBusy):
		err = apperrors.NewTooManyRequestsError("A resource check is already active; no request was queued").WithDetails(map[string]any{"reason": "resource_check_busy"})
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		e := apperrors.NewServiceUnavailableError("Resource check did not finish; it will not be retried automatically").WithDetails(map[string]any{"reason": "resource_check_interrupted"})
		e.HTTPCode = http.StatusRequestTimeout
		err = e
	}
	roadmapReply(c, http.StatusOK, v, err)
}
func (h *CareerRoadmapResourceHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c, "expected_revision") {
		roadmapBad(c)
		return
	}
	value, ok := c.GetQuery("expected_revision")
	revision, e := strconv.ParseInt(value, 10, 64)
	if !ok || e != nil || revision < 1 || revision > types.CareerRoadmapMaxRevisions || strconv.FormatInt(revision, 10) != value {
		roadmapBad(c)
		return
	}
	v, err := h.service.Capabilities(c.Request.Context(), c.Param("roadmap_id"), revision)
	roadmapResourceReply(c, v, err)
}
func roadmapResourceSelectionShape(raw json.RawMessage) bool {
	var selection struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(raw, &selection) != nil {
		return false
	}
	switch selection.Kind {
	case "task":
		return roadmapObject(raw, []string{"kind", "task_id", "resource_index"})
	case "generation_seed":
		return roadmapObject(raw, []string{"kind", "resource_index"})
	}
	return false
}
func (h *CareerRoadmapResourceHandler) Check(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		roadmapBad(c)
		return
	}
	var in types.CareerRoadmapResourceCheckWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	keys := []string{"expected_revision", "selection", "explicit_confirm"}
	if !applicationShape(raw, keys, keys, nil, nil) || !roadmapResourceSelectionShape(raw["selection"]) || !in.ExplicitConfirm {
		roadmapBad(c)
		return
	}
	v, e := h.service.Check(c.Request.Context(), c.Param("roadmap_id"), in)
	roadmapResourceReply(c, v, e)
}
