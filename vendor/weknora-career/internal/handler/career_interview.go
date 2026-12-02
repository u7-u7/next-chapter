package handler

import (
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerInterviewHandler struct {
	service interfaces.CareerInterviewService
}

func NewCareerInterviewHandler(s interfaces.CareerInterviewService) *CareerInterviewHandler {
	return &CareerInterviewHandler{s}
}
func interviewReply(c *gin.Context, status int, v any, e error) {
	if errors.Is(e, types.ErrCareerInterviewInvalid) || errors.Is(e, types.ErrCareerInterviewLimit) {
		a := apperrors.NewValidationError("Invalid private interview request")
		a.HTTPCode = http.StatusUnprocessableEntity
		if errors.Is(e, types.ErrCareerInterviewLimit) {
			a = a.WithDetails(map[string]any{"reason": "interview_capacity_exceeded"})
		}
		e = a
	}
	careerReply(c, status, v, e)
}
func interviewBad(c *gin.Context) { interviewReply(c, 0, nil, types.ErrCareerInterviewInvalid) }
func (h *CareerInterviewHandler) Create(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in types.CareerInterviewCreateWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	keys := []string{"mode", "resume_structure_id", "resume_revision", "job_structure_id", "job_revision", "idempotency_key"}
	if !applicationShape(raw, keys, keys, nil, nil) {
		interviewBad(c)
		return
	}
	v, e := h.service.Create(c.Request.Context(), in)
	interviewReply(c, 201, v, e)
}
func (h *CareerInterviewHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.Get(c.Request.Context(), c.Param("session_id"))
	interviewReply(c, 200, v, e)
}
func (h *CareerInterviewHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	l, o, e := structurePage(c)
	if e != nil || !applicationQuery(c, "mode", "status", "limit", "offset") {
		interviewBad(c)
		return
	}
	rows, total, e := h.service.List(c.Request.Context(), c.Query("mode"), c.Query("status"), l, o)
	if e != nil {
		interviewReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerInterviewHandler) Answer(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in types.CareerInterviewAnswerWrite
	raw, ok := structureDecode(c, &in, 65536)
	if !ok {
		return
	}
	keys := []string{"expected_revision", "question_id", "question_sequence", "text", "skipped", "idempotency_key"}
	if !applicationShape(raw, keys, keys, nil, nil) {
		interviewBad(c)
		return
	}
	v, e := h.service.Answer(c.Request.Context(), c.Param("session_id"), in)
	interviewReply(c, 201, v, e)
}
func interviewRevision(c *gin.Context) (int64, bool) {
	if !applicationQuery(c) {
		interviewBad(c)
		return 0, false
	}
	var in struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	raw, ok := structureDecode(c, &in, 1024)
	if !ok {
		return 0, false
	}
	if !applicationShape(raw, []string{"expected_revision"}, []string{"expected_revision"}, nil, nil) {
		interviewBad(c)
		return 0, false
	}
	return in.ExpectedRevision, true
}
func (h *CareerInterviewHandler) End(c *gin.Context) {
	careerSourceHeaders(c)
	r, ok := interviewRevision(c)
	if !ok {
		return
	}
	v, e := h.service.End(c.Request.Context(), c.Param("session_id"), r)
	interviewReply(c, 200, v, e)
}
func (h *CareerInterviewHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	r, ok := interviewRevision(c)
	if !ok {
		return
	}
	v, e := h.service.Cancel(c.Request.Context(), c.Param("session_id"), r)
	interviewReply(c, 200, v, e)
}
func (h *CareerInterviewHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	r, ok := interviewRevision(c)
	if !ok {
		return
	}
	e := h.service.Delete(c.Request.Context(), c.Param("session_id"), r)
	interviewReply(c, 200, nil, e)
}
