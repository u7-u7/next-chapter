package handler

import (
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
)

type CareerInterviewGenerationHandler struct {
	service interfaces.CareerInterviewGenerationService
}

func NewCareerInterviewGenerationHandler(s interfaces.CareerInterviewGenerationService) *CareerInterviewGenerationHandler {
	return &CareerInterviewGenerationHandler{service: s}
}
func interviewGenerationReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, careerinterviewmodel.Unavailable):
		err = apperrors.NewServiceUnavailableError("Private interview generation is unavailable").WithDetails(map[string]any{"reason": "interview_generation_unavailable"})
	case errors.Is(err, careerinterviewmodel.Forbidden):
		err = types.ErrCareerForbidden
	case errors.Is(err, careerinterviewmodel.InvalidInput):
		err = types.ErrCareerInterviewInvalid
	}
	interviewReply(c, status, value, err)
}
func (h *CareerInterviewGenerationHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.Capabilities(c.Request.Context())
	interviewGenerationReply(c, 200, v, e)
}
func (h *CareerInterviewGenerationHandler) Issue(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in types.CareerInterviewIntentWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	keys := []string{"expected_revision", "operation", "model_id"}
	if !applicationShape(raw, append(append([]string{}, keys...), "selected_memories"), keys, nil, nil) || !interviewMemorySelectionsShape(raw, in) {
		interviewBad(c)
		return
	}
	v, e := h.service.Issue(c.Request.Context(), c.Param("session_id"), in)
	interviewGenerationReply(c, 201, v, e)
}
func (h *CareerInterviewGenerationHandler) GetIntent(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.GetIntent(c.Request.Context(), c.Param("intent_id"))
	interviewGenerationReply(c, 200, v, e)
}
func (h *CareerInterviewGenerationHandler) Confirm(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in types.CareerInterviewIntentConfirmWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	keys := []string{"approve_confirmed", "idempotency_key"}
	if !applicationShape(raw, keys, keys, nil, nil) || !in.ApproveConfirmed {
		interviewBad(c)
		return
	}
	v, e := h.service.Confirm(c.Request.Context(), c.Param("intent_id"), in)
	interviewGenerationReply(c, http.StatusAccepted, v, e)
}
func (h *CareerInterviewGenerationHandler) GetRun(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.GetRun(c.Request.Context(), c.Param("run_id"))
	interviewGenerationReply(c, 200, v, e)
}
func (h *CareerInterviewGenerationHandler) GetRunByIntent(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.GetRunByIntent(c.Request.Context(), c.Param("session_id"), c.Param("intent_id"))
	interviewGenerationReply(c, 200, v, e)
}
func (h *CareerInterviewGenerationHandler) ListRuns(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") || limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		interviewBad(c)
		return
	}
	rows, total, e := h.service.ListRuns(c.Request.Context(), c.Param("session_id"), limit, offset)
	if e != nil {
		interviewGenerationReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerInterviewRunRecord{}
	}
	c.JSON(200, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerInterviewGenerationHandler) Output(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.Output(c.Request.Context(), c.Param("run_id"))
	interviewGenerationReply(c, 200, v, e)
}
func (h *CareerInterviewGenerationHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in struct{}
	raw, ok := structureDecode(c, &in, 512)
	if !ok {
		return
	}
	if raw == nil || len(raw) != 0 {
		interviewBad(c)
		return
	}
	v, e := h.service.Cancel(c.Request.Context(), c.Param("run_id"))
	interviewGenerationReply(c, 200, v, e)
}

func interviewMemorySelectionsShape(raw map[string]json.RawMessage, in types.CareerInterviewIntentWrite) bool {
	v, present := raw["selected_memories"]
	if !present {
		return true
	}
	if !roadmapArray(v, func(v json.RawMessage) bool {
		var fields map[string]json.RawMessage
		if json.Unmarshal(v, &fields) != nil || !applicationShape(fields, []string{"memory_id", "expected_revision", "recall"}, []string{"memory_id", "expected_revision"}, nil, nil) {
			return false
		}
		if proof, present := fields["recall"]; present {
			return roadmapObject(proof, []string{"query_id", "projection_id"})
		}
		return true
	}) || len(in.SelectedMemories) > types.CareerMemoryContextMaxSelected {
		return false
	}
	if in.Operation == types.CareerInterviewReviewOperation && len(in.SelectedMemories) > 0 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range in.SelectedMemories {
		id, e := uuid.Parse(p.MemoryID)
		if e != nil || id == uuid.Nil || id.String() != p.MemoryID || p.ExpectedRevision < 1 || p.ExpectedRevision > types.CareerMemoryMaxRevisions || seen[p.MemoryID] {
			return false
		}
		if p.Recall != nil {
			for _, value := range []string{p.Recall.QueryID, p.Recall.ProjectionID} {
				id, e := uuid.Parse(value)
				if e != nil || id == uuid.Nil || id.String() != value {
					return false
				}
			}
		}
		seen[p.MemoryID] = true
	}
	return true
}
