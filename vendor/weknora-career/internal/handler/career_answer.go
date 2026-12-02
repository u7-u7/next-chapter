package handler

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type CareerAnswerHandler struct{ service *service.CareerAnswerService }

func NewCareerAnswerHandler(s *service.CareerAnswerService) *CareerAnswerHandler {
	return &CareerAnswerHandler{s}
}
func (h *CareerAnswerHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Capabilities(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAnswerHandler) View(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.View(c.Request.Context(), c.Param("answer_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAnswerHandler) Recent(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Recent(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAnswerHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	var in struct{}
	raw, ok := structureDecode(c, &in, 1024)
	if !ok {
		return
	}
	if len(raw) != 0 {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	v, e := h.service.Cancel(c.Request.Context(), c.Param("answer_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAnswerHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	if c.Request.ContentLength != 0 {
		var in struct{}
		raw, ok := structureDecode(c, &in, 1024)
		if !ok {
			return
		}
		if len(raw) != 0 {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	e := h.service.Delete(c.Request.Context(), c.Param("answer_id"))
	knowledgeReply(c, 200, gin.H{"deleted": true}, e)
}
func (h *CareerAnswerHandler) Issue(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerAnswerIssue
	raw, ok := structureDecode(c, &in, 16384)
	if !ok {
		return
	}
	keys := []string{"question", "model_id", "mode", "query_id", "selections"}
	if !structureKeys(raw, keys...) {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, key := range keys {
		if !structureRequired(raw, key) {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	var refs []map[string]json.RawMessage
	if json.Unmarshal(raw["selections"], &refs) != nil || refs == nil {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, ref := range refs {
		if !structureKeys(ref, "policy_id", "generation") || !structureRequired(ref, "policy_id") || !structureRequired(ref, "generation") {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	v, e := h.service.Issue(c.Request.Context(), in)
	knowledgeReply(c, 201, v, e)
}
func (h *CareerAnswerHandler) Send(c *gin.Context) {
	careerSourceHeaders(c)
	var in struct {
		Approved       bool   `json:"approved"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	raw, ok := structureDecode(c, &in, 8192)
	if !ok {
		return
	}
	if !structureKeys(raw, "approved", "idempotency_key") || !structureRequired(raw, "approved") || !structureRequired(raw, "idempotency_key") {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	v, e := h.service.Send(c.Request.Context(), c.Param("answer_id"), in.Approved, in.IdempotencyKey)
	knowledgeReply(c, 200, v, e)
}

func (h *CareerAnswerHandler) EvaluationModels(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, e := h.service.EvaluationModels(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}

func (h *CareerAnswerHandler) IssueEvaluationPair(c *gin.Context) {
	var in types.CareerEvaluationAnswerPairIssue
	if _, ok := evaluationDecode(c, &in, []string{"model_id", "idempotency_key"}); !ok {
		return
	}
	v, e := h.service.IssueEvaluationPair(c.Request.Context(), c.Param("run_id"), c.Param("case_id"), in)
	knowledgeReply(c, 201, v, e)
}

func (h *CareerAnswerHandler) LatestEvaluationPair(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, e := h.service.LatestEvaluationPair(c.Request.Context(), c.Param("run_id"), c.Param("case_id"))
	knowledgeReply(c, 200, v, e)
}
