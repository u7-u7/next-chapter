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

type CareerMatchHandler struct{ service interfaces.CareerMatchService }

func NewCareerMatchHandler(s interfaces.CareerMatchService) *CareerMatchHandler {
	return &CareerMatchHandler{service: s}
}
func matchReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, types.ErrCareerMatchInvalid):
		err = apperrors.NewValidationError("Invalid evidence coverage review")
	case errors.Is(err, types.ErrCareerMatchLimit):
		err = apperrors.NewValidationError("Evidence coverage resource limit exceeded").WithDetails(map[string]any{"reason": "match_capacity_exceeded"})
	}
	var v *apperrors.AppError
	if errors.As(err, &v) && v.Code == apperrors.ErrValidation && v.HTTPCode == http.StatusBadRequest {
		copy := *v
		copy.HTTPCode = http.StatusUnprocessableEntity
		err = &copy
	}
	careerReply(c, status, value, err)
}
func (h *CareerMatchHandler) Create(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerMatchCreateWrite
	raw, ok := structureDecode(c, &in, 64*1024)
	if !ok {
		return
	}
	keys := []string{"resume_structure_id", "resume_revision", "job_structure_id", "job_revision", "idempotency_key"}
	if !structureKeys(raw, keys...) {
		matchReply(c, 0, nil, types.ErrCareerMatchInvalid)
		return
	}
	for _, k := range keys {
		if !structureRequired(raw, k) {
			matchReply(c, 0, nil, types.ErrCareerMatchInvalid)
			return
		}
	}
	v, err := h.service.Create(c.Request.Context(), in)
	matchReply(c, http.StatusCreated, v, err)
}
func (h *CareerMatchHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	revision, err := careerIntegerQuery(c, "revision", 0)
	if _, ok := c.Request.URL.Query()["revision"]; ok && revision < 1 {
		err = types.ErrCareerMatchInvalid
	}
	if err != nil {
		matchReply(c, 0, nil, err)
		return
	}
	v, err := h.service.Get(c.Request.Context(), c.Param("match_id"), int(revision))
	matchReply(c, http.StatusOK, v, err)
}
func matchReviewShape(raw map[string]json.RawMessage) bool {
	if !structureKeys(raw, "expected_revision", "assessments") || !structureRequired(raw, "expected_revision") || !structureRequired(raw, "assessments") {
		return false
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw["assessments"], &rows) != nil || rows == nil {
		return false
	}
	keys := []string{"requirement_id", "weight", "status", "evidence_claim_ids", "reason"}
	for _, row := range rows {
		if !structureKeys(row, keys...) {
			return false
		}
		for _, k := range keys {
			if !structureRequired(row, k) {
				return false
			}
		}
		var ids []string
		if json.Unmarshal(row["evidence_claim_ids"], &ids) != nil || ids == nil {
			return false
		}
		var elements []json.RawMessage
		if json.Unmarshal(row["evidence_claim_ids"], &elements) != nil {
			return false
		}
		for _, element := range elements {
			var value any
			if json.Unmarshal(element, &value) != nil {
				return false
			}
			if _, ok := value.(string); !ok {
				return false
			}
		}
	}
	return true
}
func (h *CareerMatchHandler) Review(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerMatchReviewWrite
	raw, ok := structureDecode(c, &in, types.CareerMatchMaxSnapshotBytes)
	if !ok {
		return
	}
	if !matchReviewShape(raw) {
		matchReply(c, 0, nil, types.ErrCareerMatchInvalid)
		return
	}
	v, err := h.service.Review(c.Request.Context(), c.Param("match_id"), in)
	matchReply(c, http.StatusOK, v, err)
}
func (h *CareerMatchHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil {
		matchReply(c, 0, nil, err)
		return
	}
	rows, total, err := h.service.List(c.Request.Context(), limit, offset)
	if err != nil {
		matchReply(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerMatchHandler) Revisions(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil {
		matchReply(c, 0, nil, err)
		return
	}
	rows, total, err := h.service.Revisions(c.Request.Context(), c.Param("match_id"), limit, offset)
	if err != nil {
		matchReply(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerMatchHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	revision, err := careerIntegerQuery(c, "expected_revision", 0)
	if revision < 1 {
		err = types.ErrCareerMatchInvalid
	}
	if err == nil {
		err = h.service.Delete(c.Request.Context(), c.Param("match_id"), int(revision))
	}
	matchReply(c, http.StatusOK, gin.H{"deleted": true}, err)
}
