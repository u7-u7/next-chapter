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

type CareerCompositionHandler struct {
	service interfaces.CareerCompositionService
}

func NewCareerCompositionHandler(s interfaces.CareerCompositionService) *CareerCompositionHandler {
	return &CareerCompositionHandler{service: s}
}
func compositionReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, types.ErrCareerCompositionInvalid):
		err = apperrors.NewValidationError("Invalid private composition")
	case errors.Is(err, types.ErrCareerCompositionLimit):
		err = apperrors.NewValidationError("Composition resource limit exceeded").WithDetails(map[string]any{"reason": "composition_capacity_exceeded"})
	}
	var v *apperrors.AppError
	if errors.As(err, &v) && v.Code == apperrors.ErrValidation && v.HTTPCode == http.StatusBadRequest {
		copy := *v
		copy.HTTPCode = http.StatusUnprocessableEntity
		err = &copy
	}
	careerReply(c, status, value, err)
}
func (h *CareerCompositionHandler) Create(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerCompositionCreateWrite
	raw, ok := structureDecode(c, &in, 64*1024)
	if !ok {
		return
	}
	keys := []string{"resume_structure_id", "resume_revision", "job_structure_id", "job_revision", "idempotency_key"}
	if !structureKeys(raw, keys...) {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	for _, k := range keys {
		if !structureRequired(raw, k) {
			compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
			return
		}
	}
	v, err := h.service.Create(c.Request.Context(), in)
	compositionReply(c, http.StatusCreated, v, err)
}
func (h *CareerCompositionHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	revision, err := careerIntegerQuery(c, "revision", 0)
	if _, ok := c.Request.URL.Query()["revision"]; ok && revision < 1 {
		err = types.ErrCareerCompositionInvalid
	}
	if err != nil {
		compositionReply(c, 0, nil, err)
		return
	}
	v, err := h.service.Get(c.Request.Context(), c.Param("composition_id"), int(revision))
	compositionReply(c, http.StatusOK, v, err)
}
func (h *CareerCompositionHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil {
		compositionReply(c, 0, nil, err)
		return
	}
	rows, total, err := h.service.List(c.Request.Context(), limit, offset)
	if err != nil {
		compositionReply(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerCompositionHandler) Revisions(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil {
		compositionReply(c, 0, nil, err)
		return
	}
	rows, total, err := h.service.Revisions(c.Request.Context(), c.Param("composition_id"), limit, offset)
	if err != nil {
		compositionReply(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerCompositionHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	revision, err := careerIntegerQuery(c, "expected_revision", 0)
	if revision < 1 {
		err = types.ErrCareerCompositionInvalid
	}
	if err == nil {
		err = h.service.Delete(c.Request.Context(), c.Param("composition_id"), int(revision))
	}
	compositionReply(c, http.StatusOK, gin.H{"deleted": true}, err)
}

func compositionReviewShape(raw map[string]json.RawMessage) bool {
	if !structureKeys(raw, "expected_revision", "blocks") || !structureRequired(raw, "expected_revision") || !structureRequired(raw, "blocks") {
		return false
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw["blocks"], &rows) != nil || len(rows) == 0 || len(rows) > types.CareerStructureMaxClaims {
		return false
	}
	keys := []string{"id", "group_ids", "confirmed", "movable"}
	for _, row := range rows {
		if !structureKeys(row, keys...) {
			return false
		}
		for _, k := range keys {
			if !structureRequired(row, k) {
				return false
			}
		}
		var ids []json.RawMessage
		if json.Unmarshal(row["group_ids"], &ids) != nil || len(ids) == 0 || len(ids) > types.CareerStructureMaxClaims {
			return false
		}
		for _, v := range ids {
			var value any
			if json.Unmarshal(v, &value) != nil {
				return false
			}
			if _, ok := value.(string); !ok {
				return false
			}
		}
	}
	return true
}
func (h *CareerCompositionHandler) Review(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerCompositionReviewWrite
	raw, ok := structureDecode(c, &in, types.CareerCompositionMaxSnapshotBytes)
	if !ok {
		return
	}
	if !compositionReviewShape(raw) {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	v, err := h.service.Review(c.Request.Context(), c.Param("composition_id"), in)
	compositionReply(c, http.StatusOK, v, err)
}
