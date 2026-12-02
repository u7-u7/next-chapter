package handler

import (
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type CareerAgentHandler struct{ service *service.CareerAgentService }

func NewCareerAgentHandler(s *service.CareerAgentService) *CareerAgentHandler {
	return &CareerAgentHandler{s}
}
func (h *CareerAgentHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Capabilities(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAgentHandler) Recent(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Recent(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAgentHandler) View(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.View(c.Request.Context(), c.Param("research_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAgentHandler) Step(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Step(c.Request.Context(), c.Param("research_id"), c.Param("step_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAgentHandler) Create(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerAgentStart
	raw, ok := structureDecode(c, &in, 16384)
	if !ok {
		return
	}
	keys := []string{"question", "model_id", "selections", "query_ids"}
	if !structureKeys(raw, keys...) {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, k := range keys {
		if !structureRequired(raw, k) {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	var refs []map[string]json.RawMessage
	if json.Unmarshal(raw["selections"], &refs) != nil || refs == nil || in.QueryIDs == nil {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, ref := range refs {
		if !structureKeys(ref, "policy_id", "generation") || !structureRequired(ref, "policy_id") || !structureRequired(ref, "generation") {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	v, e := h.service.Create(c.Request.Context(), in)
	knowledgeReply(c, 201, v, e)
}
func agentRevision(c *gin.Context) (int64, bool) {
	var in struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	raw, ok := structureDecode(c, &in, 1024)
	if !ok {
		return 0, false
	}
	if !structureKeys(raw, "expected_revision") || !structureRequired(raw, "expected_revision") || in.ExpectedRevision < 1 {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return 0, false
	}
	return in.ExpectedRevision, true
}
func (h *CareerAgentHandler) Preview(c *gin.Context) {
	careerSourceHeaders(c)
	rev, ok := agentRevision(c)
	if !ok {
		return
	}
	v, e := h.service.Preview(c.Request.Context(), c.Param("research_id"), rev)
	knowledgeReply(c, 201, v, e)
}
func (h *CareerAgentHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	rev, ok := agentRevision(c)
	if !ok {
		return
	}
	v, e := h.service.Cancel(c.Request.Context(), c.Param("research_id"), rev)
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAgentHandler) Resume(c *gin.Context) {
	careerSourceHeaders(c)
	rev, ok := agentRevision(c)
	if !ok {
		return
	}
	v, e := h.service.Resume(c.Request.Context(), c.Param("research_id"), c.Param("step_id"), rev)
	knowledgeReply(c, 200, v, e)
}
func (h *CareerAgentHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	rev, ok := agentRevision(c)
	if !ok {
		return
	}
	e := h.service.Delete(c.Request.Context(), c.Param("research_id"), rev)
	knowledgeReply(c, 200, gin.H{"deleted": true}, e)
}
func (h *CareerAgentHandler) Send(c *gin.Context) {
	careerSourceHeaders(c)
	var in struct {
		Approved         bool   `json:"approved"`
		IdempotencyKey   string `json:"idempotency_key"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	raw, ok := structureDecode(c, &in, 8192)
	if !ok {
		return
	}
	keys := []string{"approved", "idempotency_key", "expected_revision"}
	if !structureKeys(raw, keys...) {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, k := range keys {
		if !structureRequired(raw, k) {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	v, e := h.service.Send(c.Request.Context(), c.Param("research_id"), c.Param("step_id"), in.ExpectedRevision, in.Approved, in.IdempotencyKey)
	knowledgeReply(c, 200, v, e)
}
