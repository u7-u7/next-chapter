package handler

import (
	"encoding/json"
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerDiagnosisHandler struct {
	service interfaces.CareerDiagnosisService
}

func NewCareerDiagnosisHandler(s interfaces.CareerDiagnosisService) *CareerDiagnosisHandler {
	return &CareerDiagnosisHandler{s}
}
func diagnosisReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, types.ErrCareerDiagnosisInvalid):
		err = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: http.StatusUnprocessableEntity, Message: "Invalid private diagnosis request"}
	case errors.Is(err, types.ErrCareerDiagnosisLimit):
		err = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: http.StatusUnprocessableEntity, Message: "Private diagnosis capacity exceeded"}
	case errors.Is(err, types.ErrCareerDiagnosisUnavailable):
		err = apperrors.NewServiceUnavailableError("Private model diagnosis is unavailable")
	}
	var validation *apperrors.AppError
	if errors.As(err, &validation) && validation.Code == apperrors.ErrValidation && validation.HTTPCode == http.StatusBadRequest {
		copy := *validation
		copy.HTTPCode = http.StatusUnprocessableEntity
		err = &copy
	}
	careerReply(c, status, value, err)
}
func (h *CareerDiagnosisHandler) Capabilities(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Capabilities(c.Request.Context())
	diagnosisReply(c, http.StatusOK, v, e)
}
func (h *CareerDiagnosisHandler) Create(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerDiagnosisCreateWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	valid := structureKeys(raw, "extraction_run_id", "review", "model_id", "idempotency_key") && structureRequired(raw, "extraction_run_id") && structureRequired(raw, "model_id") && structureRequired(raw, "idempotency_key")
	if value, present := raw["review"]; present {
		var pin map[string]json.RawMessage
		valid = valid && structureRequired(raw, "review") && json.Unmarshal(value, &pin) == nil && structureKeys(pin, "structure_id", "revision") && structureRequired(pin, "structure_id") && structureRequired(pin, "revision")
	}
	if !valid {
		diagnosisReply(c, 0, nil, types.ErrCareerDiagnosisInvalid)
		return
	}
	v, e := h.service.Create(c.Request.Context(), c.Param("id"), c.Param("version_id"), in)
	diagnosisReply(c, http.StatusCreated, v, e)
}
func (h *CareerDiagnosisHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Get(c.Request.Context(), c.Param("report_id"))
	diagnosisReply(c, http.StatusOK, v, e)
}
func (h *CareerDiagnosisHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil {
		diagnosisReply(c, 0, nil, e)
		return
	}
	v, total, e := h.service.List(c.Request.Context(), c.Param("id"), c.Param("version_id"), limit, offset)
	if e != nil {
		diagnosisReply(c, 0, nil, e)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": v, "total": total})
}
func diagnosisEmpty(c *gin.Context) bool {
	var in struct{}
	raw, ok := structureDecode(c, &in, 1024)
	return ok && len(raw) == 0
}
func (h *CareerDiagnosisHandler) Issue(c *gin.Context) {
	careerSourceHeaders(c)
	if !diagnosisEmpty(c) {
		return
	}
	v, e := h.service.Issue(c.Request.Context(), c.Param("report_id"), c.Param("call_id"))
	diagnosisReply(c, http.StatusCreated, v, e)
}
func (h *CareerDiagnosisHandler) Intent(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Intent(c.Request.Context(), c.Param("intent_id"))
	diagnosisReply(c, http.StatusOK, v, e)
}
func (h *CareerDiagnosisHandler) Confirm(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerDiagnosisConfirmWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	if !structureKeys(raw, "approved", "idempotency_key") || !structureRequired(raw, "approved") || !structureRequired(raw, "idempotency_key") || !in.Approved {
		diagnosisReply(c, 0, nil, types.ErrCareerDiagnosisInvalid)
		return
	}
	v, e := h.service.Confirm(c.Request.Context(), c.Param("intent_id"), in)
	diagnosisReply(c, http.StatusOK, v, e)
}
func (h *CareerDiagnosisHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	if !diagnosisEmpty(c) {
		return
	}
	v, e := h.service.Cancel(c.Request.Context(), c.Param("report_id"))
	diagnosisReply(c, http.StatusOK, v, e)
}
func (h *CareerDiagnosisHandler) Findings(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil {
		diagnosisReply(c, 0, nil, e)
		return
	}
	v, total, e := h.service.Findings(c.Request.Context(), c.Param("report_id"), limit, offset)
	if e != nil {
		diagnosisReply(c, 0, nil, e)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": v, "total": total})
}
func (h *CareerDiagnosisHandler) GetReview(c *gin.Context) {
	careerSourceHeaders(c)
	revision, e := careerIntegerQuery(c, "revision", 0)
	if e == nil {
		if _, present := c.Request.URL.Query()["revision"]; present && revision < 1 {
			e = types.ErrCareerDiagnosisInvalid
		}
	}
	if e != nil {
		diagnosisReply(c, 0, nil, e)
		return
	}
	v, e := h.service.GetReview(c.Request.Context(), c.Param("report_id"), int(revision))
	diagnosisReply(c, http.StatusOK, v, e)
}
func (h *CareerDiagnosisHandler) Review(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerDiagnosisReviewWrite
	raw, ok := structureDecode(c, &in, 1<<20)
	if !ok {
		return
	}
	valid := structureKeys(raw, "expected_review_revision", "decisions") && structureRequired(raw, "expected_review_revision") && structureRequired(raw, "decisions")
	var rows []map[string]json.RawMessage
	valid = valid && json.Unmarshal(raw["decisions"], &rows) == nil && rows != nil
	for _, row := range rows {
		valid = valid && structureKeys(row, "finding_id", "status") && structureRequired(row, "finding_id") && structureRequired(row, "status")
	}
	if !valid {
		diagnosisReply(c, 0, nil, types.ErrCareerDiagnosisInvalid)
		return
	}
	v, e := h.service.Review(c.Request.Context(), c.Param("report_id"), in)
	diagnosisReply(c, http.StatusOK, v, e)
}
