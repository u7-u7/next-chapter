package handler

import (
	"encoding/json"
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
)

type CareerMemoryHandler struct {
	service interfaces.CareerMemoryService
}

func NewCareerMemoryHandler(s interfaces.CareerMemoryService) *CareerMemoryHandler {
	return &CareerMemoryHandler{service: s}
}
func memoryReply(c *gin.Context, status int, v any, err error) {
	if errors.Is(err, types.ErrCareerMemoryInvalid) {
		e := apperrors.NewValidationError("Invalid private memory request")
		e.HTTPCode = http.StatusUnprocessableEntity
		err = e
	} else if errors.Is(err, types.ErrCareerMemoryLimit) {
		e := apperrors.NewValidationError("Private memory capacity exceeded")
		e.HTTPCode = http.StatusConflict
		err = e.WithDetails(map[string]any{"reason": "memory_capacity_exceeded"})
	}
	careerReply(c, status, v, err)
}
func memoryBad(c *gin.Context) { memoryReply(c, 0, nil, types.ErrCareerMemoryInvalid) }
func memoryDecode(c *gin.Context, target any, keys []string) (map[string]json.RawMessage, bool) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		memoryBad(c)
		return nil, false
	}
	raw, ok := structureDecode(c, target, types.CareerMemoryMaxRequestBytes)
	if !ok {
		return nil, false
	}
	if !applicationShape(raw, keys, keys, nil, nil) {
		memoryBad(c)
		return nil, false
	}
	return raw, true
}
func memorySourcesShape(raw json.RawMessage) bool {
	return roadmapArray(raw, func(v json.RawMessage) bool {
		var ref struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(v, &ref) != nil {
			return false
		}
		switch ref.Kind {
		case "match_requirement":
			return roadmapObject(v, []string{"kind", "report_id", "revision", "requirement_id"})
		case "interview_review_dimension":
			return roadmapObject(v, []string{"kind", "run_id", "dimension_id"})
		case "roadmap_checkin":
			return roadmapObject(v, []string{"kind", "roadmap_id", "revision", "checkin_id"})
		}
		return false
	})
}
func (h *CareerMemoryHandler) Create(c *gin.Context) {
	var in types.CareerMemoryCreateWrite
	raw, ok := memoryDecode(c, &in, []string{"kind", "content", "source_refs", "idempotency_key"})
	if !ok {
		return
	}
	if !memorySourcesShape(raw["source_refs"]) {
		memoryBad(c)
		return
	}
	v, e := h.service.Create(c.Request.Context(), in)
	memoryReply(c, 201, v, e)
}
func (h *CareerMemoryHandler) Edit(c *gin.Context) {
	var in types.CareerMemoryEditWrite
	if _, ok := memoryDecode(c, &in, []string{"kind", "content", "expected_revision", "idempotency_key"}); !ok {
		return
	}
	v, e := h.service.Edit(c.Request.Context(), c.Param("memory_id"), in)
	memoryReply(c, 200, v, e)
}
func (h *CareerMemoryHandler) Confirm(c *gin.Context) {
	var in types.CareerMemoryConfirmWrite
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		memoryBad(c)
		return
	}
	raw, ok := structureDecode(c, &in, types.CareerMemoryMaxRequestBytes)
	if !ok {
		return
	}
	if !applicationShape(raw, []string{"expected_revision", "explicit_confirm", "idempotency_key", "usage_policy"}, []string{"expected_revision", "explicit_confirm", "idempotency_key"}, nil, nil) {
		memoryBad(c)
		return
	}
	if policy, present := raw["usage_policy"]; present {
		if !roadmapObject(policy, []string{"purposes", "use_until"}) {
			memoryBad(c)
			return
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(policy, &fields) != nil || !roadmapArray(fields["purposes"], func(value json.RawMessage) bool { var purpose string; return json.Unmarshal(value, &purpose) == nil }) {
			memoryBad(c)
			return
		}
	}

	if !in.ExplicitConfirm {
		memoryBad(c)
		return
	}
	v, e := h.service.Confirm(c.Request.Context(), c.Param("memory_id"), in)
	memoryReply(c, 200, v, e)
}
func (h *CareerMemoryHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c, "revision") {
		memoryBad(c)
		return
	}
	revision := int64(0)
	if value, ok := c.GetQuery("revision"); ok {
		n, e := strconv.ParseInt(value, 10, 64)
		if e != nil || n < 1 || n > types.CareerMemoryMaxRevisions || strconv.FormatInt(n, 10) != value {
			memoryBad(c)
			return
		}
		revision = n
	}
	v, e := h.service.Get(c.Request.Context(), c.Param("memory_id"), revision)
	memoryReply(c, 200, v, e)
}
func memoryPaging(c *gin.Context) (int, int, bool) {
	careerSourceHeaders(c)
	l, o, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") || l < 1 || l > 100 || o < 0 || o > 10000 {
		memoryBad(c)
		return 0, 0, false
	}
	return l, o, true
}
func (h *CareerMemoryHandler) List(c *gin.Context) {
	l, o, ok := memoryPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.List(c.Request.Context(), l, o)
	if e != nil {
		memoryReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerMemorySummary{}
	}
	memoryReply(c, 200, gin.H{"items": rows, "total": total, "limit": l, "offset": o}, nil)
}
func (h *CareerMemoryHandler) Revisions(c *gin.Context) {
	l, o, ok := memoryPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.Revisions(c.Request.Context(), c.Param("memory_id"), l, o)
	if e != nil {
		memoryReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerMemoryRevisionSummary{}
	}
	memoryReply(c, 200, gin.H{"items": rows, "total": total, "limit": l, "offset": o}, nil)
}
func (h *CareerMemoryHandler) remove(c *gin.Context, reject bool) {
	var in types.CareerMemoryDeleteWrite
	if _, ok := memoryDecode(c, &in, []string{"expected_revision", "idempotency_key"}); !ok {
		return
	}
	var v *types.CareerMemoryDeletionResult
	var e error
	if reject {
		v, e = h.service.Reject(c.Request.Context(), c.Param("memory_id"), in)
	} else {
		v, e = h.service.Delete(c.Request.Context(), c.Param("memory_id"), in)
	}
	memoryReply(c, 200, v, e)
}
func (h *CareerMemoryHandler) Reject(c *gin.Context) { h.remove(c, true) }
func (h *CareerMemoryHandler) Delete(c *gin.Context) { h.remove(c, false) }
