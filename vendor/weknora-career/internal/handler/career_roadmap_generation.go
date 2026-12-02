package handler

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerRoadmapGenerationHandler struct {
	service interfaces.CareerRoadmapGenerationService
}

func NewCareerRoadmapGenerationHandler(s interfaces.CareerRoadmapGenerationService) *CareerRoadmapGenerationHandler {
	return &CareerRoadmapGenerationHandler{service: s}
}
func roadmapGenerationReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, careerroadmapmodel.Unavailable):
		err = apperrors.NewServiceUnavailableError("Private roadmap generation is unavailable").WithDetails(map[string]any{"reason": "roadmap_generation_unavailable"})
	case errors.Is(err, careerroadmapmodel.Forbidden):
		err = types.ErrCareerForbidden
	case errors.Is(err, careerroadmapmodel.InvalidInput):
		err = types.ErrCareerRoadmapInvalid
	}
	roadmapReply(c, status, value, err)
}
func roadmapGenerationRead(c *gin.Context) bool {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		roadmapBad(c)
		return false
	}
	return true
}
func (h *CareerRoadmapGenerationHandler) Capabilities(c *gin.Context) {
	if !roadmapGenerationRead(c) {
		return
	}
	v, e := h.service.Capabilities(c.Request.Context())
	roadmapGenerationReply(c, 200, v, e)
}
func (h *CareerRoadmapGenerationHandler) Issue(c *gin.Context) {
	var in types.CareerRoadmapGenerationIntentWrite
	if _, ok := roadmapDecode(c, &in, []string{"expected_revision", "model_id"}, "adjustment_task_ids"); !ok {
		return
	}
	if !types.CareerRoadmapAdjustmentIDsValid(in.AdjustmentTaskIDs) {
		roadmapBad(c)
		return
	}
	v, e := h.service.IssueIntent(c.Request.Context(), c.Param("roadmap_id"), in)
	roadmapGenerationReply(c, http.StatusCreated, v, e)
}
func (h *CareerRoadmapGenerationHandler) GetIntent(c *gin.Context) {
	if !roadmapGenerationRead(c) {
		return
	}
	v, e := h.service.GetIntent(c.Request.Context(), c.Param("intent_id"))
	roadmapGenerationReply(c, 200, v, e)
}
func (h *CareerRoadmapGenerationHandler) Confirm(c *gin.Context) {
	var in types.CareerRoadmapGenerationConfirmWrite
	if _, ok := roadmapDecode(c, &in, []string{"approve_confirmed", "idempotency_key"}); !ok {
		return
	}
	if !in.ApproveConfirmed {
		roadmapBad(c)
		return
	}
	v, e := h.service.ConfirmIntent(c.Request.Context(), c.Param("intent_id"), in)
	roadmapGenerationReply(c, 200, v, e)
}
func (h *CareerRoadmapGenerationHandler) GetRun(c *gin.Context) {
	if !roadmapGenerationRead(c) {
		return
	}
	v, e := h.service.GetRun(c.Request.Context(), c.Param("run_id"))
	roadmapGenerationReply(c, 200, v, e)
}
func (h *CareerRoadmapGenerationHandler) Output(c *gin.Context) {
	if !roadmapGenerationRead(c) {
		return
	}
	v, e := h.service.Output(c.Request.Context(), c.Param("run_id"))
	roadmapGenerationReply(c, 200, v, e)
}
func (h *CareerRoadmapGenerationHandler) Cancel(c *gin.Context) {
	var in struct{}
	if _, ok := roadmapDecode(c, &in, []string{}); !ok {
		return
	}
	v, e := h.service.CancelRun(c.Request.Context(), c.Param("run_id"))
	roadmapGenerationReply(c, 200, v, e)
}
