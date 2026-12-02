package handler

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerVectorQueryHandler struct {
	service interfaces.CareerVectorQueryService
}

func NewCareerVectorQueryHandler(s interfaces.CareerVectorQueryService) *CareerVectorQueryHandler {
	return &CareerVectorQueryHandler{s}
}
func (h *CareerVectorQueryHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Capabilities(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerVectorQueryHandler) Recent(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Recent(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerVectorQueryHandler) View(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.View(c.Request.Context(), c.Param("query_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerVectorQueryHandler) Result(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Result(c.Request.Context(), c.Param("query_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerVectorQueryHandler) Progress(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Progress(c.Request.Context(), c.Param("policy_id"), c.Query("model_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerVectorQueryHandler) Issue(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerVectorQueryIssue
	raw, ok := structureDecode(c, &in, 32768)
	if !ok {
		return
	}
	if !structureKeys(raw, "selections", "model_id", "query", "mode", "top_k") {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, key := range []string{"selections", "model_id", "query", "mode", "top_k"} {
		if !structureRequired(raw, key) {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	var selections []map[string]json.RawMessage
	if json.Unmarshal(raw["selections"], &selections) != nil || selections == nil {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, v := range selections {
		if !structureKeys(v, "policy_id", "generation") || !structureRequired(v, "policy_id") || !structureRequired(v, "generation") {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	v, e := h.service.Issue(c.Request.Context(), in)
	knowledgeReply(c, 201, v, e)
}
func (h *CareerVectorQueryHandler) Send(c *gin.Context) {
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
	v, e := h.service.Send(c.Request.Context(), c.Param("query_id"), in.Approved, in.IdempotencyKey)
	knowledgeReply(c, 200, v, e)
}
