package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerEvaluationRunHandler struct {
	service interfaces.CareerEvaluationRunService
}

func NewCareerEvaluationRunHandler(service interfaces.CareerEvaluationRunService) *CareerEvaluationRunHandler {
	return &CareerEvaluationRunHandler{service: service}
}

func evaluationRunReply(c *gin.Context, status int, value any, err error) {
	if errors.Is(err, types.ErrCareerEvaluationRunUnavailable) {
		err = types.ErrCareerNativeIndexUnavailable
	}
	evaluationReply(c, status, value, err)
}

func (h *CareerEvaluationRunHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, err := h.service.Capabilities(c.Request.Context())
	evaluationRunReply(c, http.StatusOK, v, err)
}

func (h *CareerEvaluationRunHandler) Issue(c *gin.Context) {
	var in types.CareerEvaluationRunIssueWrite
	raw, ok := evaluationDecode(c, &in, []string{"dataset_revision", "purpose", "k", "projection_ids"})
	if !ok {
		return
	}
	if !roadmapArray(raw["projection_ids"], func(json.RawMessage) bool { return true }) {
		evaluationBad(c)
		return
	}
	v, err := h.service.Issue(c.Request.Context(), c.Param("dataset_id"), in)
	evaluationRunReply(c, http.StatusCreated, v, err)
}

func (h *CareerEvaluationRunHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, err := h.service.Get(c.Request.Context(), c.Param("run_id"))
	evaluationRunReply(c, http.StatusOK, v, err)
}

func (h *CareerEvaluationRunHandler) List(c *gin.Context) {
	limit, offset, ok := evaluationPaging(c)
	if !ok {
		return
	}
	items, total, err := h.service.List(c.Request.Context(), c.Param("dataset_id"), limit, offset)
	if items == nil {
		items = []types.CareerEvaluationRun{}
	}
	evaluationRunReply(c, http.StatusOK, gin.H{"items": items, "total": total, "limit": limit, "offset": offset}, err)
}

func (h *CareerEvaluationRunHandler) Confirm(c *gin.Context) {
	var in types.CareerEvaluationRunConfirmWrite
	if _, ok := evaluationDecode(c, &in, []string{"approve_confirmed", "idempotency_key"}); !ok {
		return
	}
	if !in.ApproveConfirmed {
		evaluationBad(c)
		return
	}
	v, err := h.service.Confirm(c.Request.Context(), c.Param("run_id"), in)
	evaluationRunReply(c, http.StatusAccepted, v, err)
}

func (h *CareerEvaluationRunHandler) Cancel(c *gin.Context) {
	var in struct{}
	if _, ok := evaluationDecode(c, &in, []string{}); !ok {
		return
	}
	v, err := h.service.Cancel(c.Request.Context(), c.Param("run_id"))
	evaluationRunReply(c, http.StatusOK, v, err)
}

func (h *CareerEvaluationRunHandler) AnswerInputs(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, e := h.service.AnswerInputs(c.Request.Context(), c.Param("run_id"), c.Param("case_id"))
	evaluationRunReply(c, http.StatusOK, v, e)
}
