package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerKnowledgeHandler struct {
	service interfaces.CareerKnowledgeService
}

func NewCareerKnowledgeHandler(s interfaces.CareerKnowledgeService) *CareerKnowledgeHandler {
	return &CareerKnowledgeHandler{s}
}
func (h *CareerKnowledgeHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Capabilities(c.Request.Context())
	knowledgeReply(c, 200, v, e)
}
func (h *CareerKnowledgeHandler) Sources(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil {
		knowledgeReply(c, 0, nil, e)
		return
	}
	rows, total, e := h.service.Sources(c.Request.Context(), limit, offset)
	if e != nil {
		knowledgeReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerKnowledgeHandler) Source(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Source(c.Request.Context(), c.Param("policy_id"))
	knowledgeReply(c, 200, v, e)
}
func (h *CareerKnowledgeHandler) Publish(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerKnowledgePublish
	raw, ok := structureDecode(c, &in, 64*1024)
	if !ok {
		return
	}
	if !structureKeys(raw, "document_kind", "document_id", "version_id", "extraction_run_id", "explicit_confirm", "idempotency_key") {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, key := range []string{"document_kind", "document_id", "version_id", "explicit_confirm", "idempotency_key"} {
		if !structureRequired(raw, key) {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	if _, present := raw["extraction_run_id"]; present && !structureRequired(raw, "extraction_run_id") {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	v, e := h.service.Publish(c.Request.Context(), in)
	knowledgeReply(c, http.StatusCreated, v, e)
}
func (h *CareerKnowledgeHandler) Revoke(c *gin.Context) {
	careerSourceHeaders(c)
	generation, e := careerIntegerQuery(c, "expected_generation", 0)
	if e != nil {
		knowledgeReply(c, 0, nil, e)
		return
	}
	v, e := h.service.Revoke(c.Request.Context(), c.Param("policy_id"), generation)
	knowledgeReply(c, 200, v, e)
}
func (h *CareerKnowledgeHandler) Search(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerKnowledgeSearch
	raw, ok := structureDecode(c, &in, 64*1024)
	if !ok {
		return
	}
	if !structureKeys(raw, "selections", "query", "top_k") || !structureRequired(raw, "selections") || !structureRequired(raw, "query") || !structureRequired(raw, "top_k") {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	var selected []map[string]json.RawMessage
	if json.Unmarshal(raw["selections"], &selected) != nil || selected == nil {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	for _, v := range selected {
		if !structureKeys(v, "policy_id", "generation") || !structureRequired(v, "policy_id") || !structureRequired(v, "generation") {
			knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
			return
		}
	}
	// Older servers ignore this header and return keyword hits without an echo.
	const modeHeader = "X-Career-Search-Mode"
	in.Mode = c.GetHeader(modeHeader)
	if in.Mode == "" {
		in.Mode = "keyword"
	}
	if in.Mode != "keyword" && in.Mode != "vector" && in.Mode != "hybrid" {
		knowledgeReply(c, 0, nil, types.ErrCareerNativeInvalid)
		return
	}
	v, e := h.service.Search(c.Request.Context(), in)
	if e == nil {
		c.Header(modeHeader, in.Mode)
	}
	knowledgeReply(c, 200, v, e)
}
func knowledgeReply(c *gin.Context, status int, v any, e error) {
	switch {
	case errors.Is(e, types.ErrCareerNativeInvalid):
		e = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Invalid private knowledge request"}
	case errors.Is(e, types.ErrCareerNativeLimit):
		e = apperrors.NewConflictError("Private index capacity exceeded").WithDetails(map[string]string{"reason": "private_index_capacity"})
	case errors.Is(e, types.ErrCareerNativeIndexUnavailable):
		e = apperrors.NewServiceUnavailableError("Private knowledge retrieval is unavailable")
	}
	careerReply(c, status, v, e)
}
