package handler

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerEmbeddingHandler struct {
	service interfaces.CareerEmbeddingService
}

func NewCareerEmbeddingHandler(s interfaces.CareerEmbeddingService) *CareerEmbeddingHandler {
	return &CareerEmbeddingHandler{s}
}
func (h *CareerEmbeddingHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Capabilities(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerEmbeddingHandler) Intent(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Intent(c.Request.Context(), c.Param("intent_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerEmbeddingHandler) Run(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Run(c.Request.Context(), c.Param("run_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerEmbeddingHandler) Issue(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerEmbeddingIssue
	raw, ok := structureDecode(c, &in, 8192)
	if !ok {
		return
	}
	if !structureKeys(raw, "policy_id", "generation", "model_id", "offset") || !structureRequired(raw, "policy_id") || !structureRequired(raw, "generation") || !structureRequired(raw, "model_id") || !structureRequired(raw, "offset") {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	v, e := h.service.Issue(c.Request.Context(), in)
	knowledgeReply(c, 201, v, e)
}
func (h *CareerEmbeddingHandler) Send(c *gin.Context) {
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
	v, e := h.service.Send(c.Request.Context(), c.Param("intent_id"), in.Approved, in.IdempotencyKey)
	knowledgeReply(c, 200, v, e)
}
