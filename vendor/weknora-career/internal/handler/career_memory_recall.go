package handler

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type CareerMemoryRecallHandler struct {
	service *service.CareerMemoryRecallService
}

func NewCareerMemoryRecallHandler(s *service.CareerMemoryRecallService) *CareerMemoryRecallHandler {
	return &CareerMemoryRecallHandler{s}
}
func recallReply(c *gin.Context, status int, v any, e error) {
	if errors.Is(e, types.ErrCareerRecallInvalid) {
		e = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Invalid private memory recall request"}
	}
	memoryReply(c, status, v, e)
}
func (h *CareerMemoryRecallHandler) Capabilities(c *gin.Context) {
	if !projectionQuery(c) {
		return
	}
	v, e := h.service.Capabilities(c.Request.Context())
	recallReply(c, 200, v, e)
}
func (h *CareerMemoryRecallHandler) Recent(c *gin.Context) {
	if !projectionQuery(c) {
		return
	}
	v, e := h.service.Recent(c.Request.Context())
	recallReply(c, 200, gin.H{"items": v}, e)
}
func (h *CareerMemoryRecallHandler) Issue(c *gin.Context) {
	var in types.CareerRecallIssue
	if _, ok := memoryDecode(c, &in, []string{"projection_ids", "purpose", "query", "top_k"}); !ok {
		return
	}
	v, e := h.service.Issue(c.Request.Context(), in)
	recallReply(c, 201, v, e)
}
func (h *CareerMemoryRecallHandler) Result(c *gin.Context) {
	if !projectionQuery(c) {
		return
	}
	v, e := h.service.Result(c.Request.Context(), c.Param("recall_id"))
	recallReply(c, 200, v, e)
}
func (h *CareerMemoryRecallHandler) Send(c *gin.Context) {
	var in types.CareerProjectionApprove
	if _, ok := memoryDecode(c, &in, []string{"explicit_confirm", "idempotency_key"}); !ok {
		return
	}
	v, e := h.service.Send(c.Request.Context(), c.Param("recall_id"), in.ExplicitConfirm, in.IdempotencyKey)
	recallReply(c, 200, v, e)
}
func (h *CareerMemoryRecallHandler) Delete(c *gin.Context) {
	var in struct{}
	if _, ok := memoryDecode(c, &in, []string{}); !ok {
		return
	}
	e := h.service.Delete(c.Request.Context(), c.Param("recall_id"))
	recallReply(c, 200, gin.H{"deleted": true}, e)
}
