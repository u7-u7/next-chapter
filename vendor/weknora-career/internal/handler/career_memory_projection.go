package handler

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerProjectionHandler struct {
	service *service.CareerProjectionService
}

func NewCareerProjectionHandler(s *service.CareerProjectionService) *CareerProjectionHandler {
	return &CareerProjectionHandler{s}
}
func projectionReply(c *gin.Context, status int, v any, e error) {
	if errors.Is(e, types.ErrCareerProjectionInvalid) {
		e = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Invalid private projection request"}
	}
	memoryReply(c, status, v, e)
}
func projectionQuery(c *gin.Context, keys ...string) bool {
	careerSourceHeaders(c)
	if !applicationQuery(c, keys...) {
		projectionReply(c, 0, nil, types.ErrCareerProjectionInvalid)
		return false
	}
	return true
}
func (h *CareerProjectionHandler) Capabilities(c *gin.Context) {
	if !projectionQuery(c) {
		return
	}
	v, e := h.service.Capabilities(c.Request.Context())
	projectionReply(c, 200, v, e)
}
func (h *CareerProjectionHandler) Issue(c *gin.Context) {
	var in types.CareerProjectionIssue
	if _, ok := memoryDecode(c, &in, []string{"memory_id", "expected_revision", "purpose", "use_until"}); !ok {
		return
	}
	v, e := h.service.Issue(c.Request.Context(), in)
	projectionReply(c, 201, v, e)
}
func (h *CareerProjectionHandler) Confirm(c *gin.Context) {
	var in types.CareerProjectionApprove
	if _, ok := memoryDecode(c, &in, []string{"explicit_confirm", "idempotency_key"}); !ok {
		return
	}
	v, e := h.service.Confirm(c.Request.Context(), c.Param("intent_id"), in)
	projectionReply(c, http.StatusAccepted, v, e)
}
func (h *CareerProjectionHandler) Get(c *gin.Context) {
	if !projectionQuery(c) {
		return
	}
	v, e := h.service.Get(c.Request.Context(), c.Param("projection_id"))
	projectionReply(c, 200, v, e)
}
func (h *CareerProjectionHandler) List(c *gin.Context) {
	if !projectionQuery(c, "limit", "offset", "memory_id") {
		return
	}
	l, o, e := structurePage(c)
	if e != nil {
		projectionReply(c, 0, nil, types.ErrCareerProjectionInvalid)
		return
	}
	rows, total, e := h.service.List(c.Request.Context(), c.Query("memory_id"), l, o)
	projectionReply(c, 200, gin.H{"items": rows, "total": total, "limit": l, "offset": o}, e)
}
func (h *CareerProjectionHandler) Revoke(c *gin.Context) {
	var in struct{}
	if _, ok := memoryDecode(c, &in, []string{}); !ok {
		return
	}
	v, e := h.service.Revoke(c.Request.Context(), c.Param("projection_id"))
	projectionReply(c, 200, v, e)
}
