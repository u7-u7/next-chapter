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

type CareerRoadmapHandler struct {
	service interfaces.CareerRoadmapService
}

func NewCareerRoadmapHandler(s interfaces.CareerRoadmapService) *CareerRoadmapHandler {
	return &CareerRoadmapHandler{service: s}
}
func roadmapReply(c *gin.Context, status int, v any, err error) {
	if errors.Is(err, types.ErrCareerRoadmapInvalid) || errors.Is(err, types.ErrCareerRoadmapLimit) {
		e := apperrors.NewValidationError("Invalid private learning plan request")
		e.HTTPCode = http.StatusUnprocessableEntity
		if errors.Is(err, types.ErrCareerRoadmapLimit) {
			e = e.WithDetails(map[string]any{"reason": "roadmap_capacity_exceeded"})
		} else {
			var validation *types.CareerRoadmapValidationError
			if errors.As(err, &validation) {
				e = e.WithDetails(map[string]any{"reason": validation.Reason, "task_ids": validation.TaskIDs})
			}
		}
		err = e
	}
	careerReply(c, status, v, err)
}
func roadmapBad(c *gin.Context) { roadmapReply(c, 0, nil, types.ErrCareerRoadmapInvalid) }
func roadmapDecode(c *gin.Context, target any, keys []string, optional ...string) (map[string]json.RawMessage, bool) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		roadmapBad(c)
		return nil, false
	}
	raw, ok := structureDecode(c, target, types.CareerRoadmapMaxRequestBytes)
	if !ok {
		return nil, false
	}
	allowed := append(append([]string{}, keys...), optional...)
	if !applicationShape(raw, allowed, keys, nil, nil) {
		roadmapBad(c)
		return nil, false
	}
	return raw, true
}
func roadmapObject(raw json.RawMessage, keys []string) bool {
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	return applicationShape(v, keys, keys, nil, nil)
}
func roadmapArray(raw json.RawMessage, check func(json.RawMessage) bool) bool {
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return false
	}
	for _, v := range values {
		if string(v) == "null" || !check(v) {
			return false
		}
	}
	return true
}
func roadmapPlanShape(raw map[string]json.RawMessage) bool {
	// The seed is an optional strict object, never an opaque client evidence blob.
	if seed, present := raw["generation_seed"]; present {
		var fields map[string]json.RawMessage
		if !roadmapObject(seed, []string{"source_refs", "resources"}) || json.Unmarshal(seed, &fields) != nil ||
			!roadmapArray(fields["source_refs"], roadmapSourceShape) || !roadmapArray(fields["resources"], roadmapResourceShape) {
			return false
		}
	}
	var goal map[string]json.RawMessage
	if !roadmapObject(raw["confirmed_goal"], []string{"title", "target_role", "skills", "user_confirmed"}) || json.Unmarshal(raw["confirmed_goal"], &goal) != nil {
		return false
	}
	if !roadmapArray(goal["skills"], func(json.RawMessage) bool { return true }) {
		return false
	}
	return roadmapArray(raw["tasks"], func(task json.RawMessage) bool {
		keys := []string{"id", "title", "description", "skill_keys", "estimate_minutes", "scheduled_date", "dependency_ids", "resources", "source_refs"}
		if !roadmapObject(task, keys) {
			return false
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(task, &fields)
		for _, name := range []string{"skill_keys", "dependency_ids"} {
			if !roadmapArray(fields[name], func(json.RawMessage) bool { return true }) {
				return false
			}
		}
		if !roadmapArray(fields["resources"], roadmapResourceShape) {
			return false
		}
		return roadmapArray(fields["source_refs"], roadmapSourceShape)
	})
}
func roadmapResourceShape(v json.RawMessage) bool {
	return roadmapObject(v, []string{"title", "url"})
}
func roadmapSourceShape(v json.RawMessage) bool {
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
	}
	return false
}

var roadmapContentKeys = []string{"confirmed_goal", "timezone", "window_start", "daily_capacity_minutes", "tasks"}

func (h *CareerRoadmapHandler) Create(c *gin.Context) {
	var in types.CareerRoadmapCreateWrite
	keys := append(append([]string{}, roadmapContentKeys...), "explicit_confirm", "idempotency_key")
	raw, ok := roadmapDecode(c, &in, keys, "generation_seed")
	if !ok {
		return
	}
	if !roadmapPlanShape(raw) || !in.ExplicitConfirm || !in.ConfirmedGoal.UserConfirmed {
		roadmapBad(c)
		return
	}
	v, e := h.service.Create(c.Request.Context(), in)
	roadmapReply(c, 201, v, e)
}
func (h *CareerRoadmapHandler) Edit(c *gin.Context) {
	var in types.CareerRoadmapEditWrite
	keys := append(append([]string{}, roadmapContentKeys...), "expected_revision", "explicit_confirm", "idempotency_key")
	raw, ok := roadmapDecode(c, &in, keys, "generation_seed")
	if !ok {
		return
	}
	if !roadmapPlanShape(raw) || !in.ExplicitConfirm || !in.ConfirmedGoal.UserConfirmed {
		roadmapBad(c)
		return
	}
	v, e := h.service.Edit(c.Request.Context(), c.Param("roadmap_id"), in)
	roadmapReply(c, 200, v, e)
}
func (h *CareerRoadmapHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c, "revision") {
		roadmapBad(c)
		return
	}
	revision := int64(0)
	if value, ok := c.GetQuery("revision"); ok {
		n, e := strconv.ParseInt(value, 10, 64)
		if e != nil || n < 1 || n > types.CareerRoadmapMaxRevisions || strconv.FormatInt(n, 10) != value {
			roadmapBad(c)
			return
		}
		revision = n
	}
	v, e := h.service.Get(c.Request.Context(), c.Param("roadmap_id"), revision)
	roadmapReply(c, 200, v, e)
}
func roadmapPaging(c *gin.Context) (int, int, bool) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") || limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		roadmapBad(c)
		return 0, 0, false
	}
	return limit, offset, true
}
func (h *CareerRoadmapHandler) List(c *gin.Context) {
	l, o, ok := roadmapPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.List(c.Request.Context(), l, o)
	if e != nil {
		roadmapReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerRoadmapSummary{}
	}
	c.JSON(200, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerRoadmapHandler) Revisions(c *gin.Context) {
	l, o, ok := roadmapPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.Revisions(c.Request.Context(), c.Param("roadmap_id"), l, o)
	if e != nil {
		roadmapReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerRoadmapRevisionSummary{}
	}
	c.JSON(200, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerRoadmapHandler) Preview(c *gin.Context) {
	var in types.CareerRoadmapPreviewWrite
	if _, ok := roadmapDecode(c, &in, []string{"expected_revision", "window_start", "daily_capacity_minutes"}); !ok {
		return
	}
	v, e := h.service.Preview(c.Request.Context(), c.Param("roadmap_id"), in)
	roadmapReply(c, 200, v, e)
}
func (h *CareerRoadmapHandler) Reschedule(c *gin.Context) {
	var in types.CareerRoadmapRescheduleWrite
	raw, ok := roadmapDecode(c, &in, []string{"expected_revision", "window_start", "daily_capacity_minutes", "algorithm_version", "assignments", "digest", "explicit_confirm", "idempotency_key"})
	if !ok {
		return
	}
	if !in.ExplicitConfirm || !roadmapArray(raw["assignments"], func(v json.RawMessage) bool { return roadmapObject(v, []string{"task_id", "scheduled_date"}) }) {
		roadmapBad(c)
		return
	}
	v, e := h.service.Reschedule(c.Request.Context(), c.Param("roadmap_id"), in)
	roadmapReply(c, 200, v, e)
}
func (h *CareerRoadmapHandler) Checkin(c *gin.Context) {
	var in types.CareerRoadmapCheckinWrite
	if _, ok := roadmapDecode(c, &in, []string{"expected_revision", "task_id", "kind", "note", "reported_date", "idempotency_key"}); !ok {
		return
	}
	v, e := h.service.Checkin(c.Request.Context(), c.Param("roadmap_id"), in)
	roadmapReply(c, 201, v, e)
}
func (h *CareerRoadmapHandler) Revoke(c *gin.Context) {
	var in types.CareerRoadmapRevokeWrite
	if _, ok := roadmapDecode(c, &in, []string{"expected_revision", "reason", "idempotency_key"}); !ok {
		return
	}
	v, e := h.service.Revoke(c.Request.Context(), c.Param("roadmap_id"), c.Param("checkin_id"), in)
	roadmapReply(c, 200, v, e)
}
func (h *CareerRoadmapHandler) Delete(c *gin.Context) {
	var in types.CareerRoadmapDeleteWrite
	if _, ok := roadmapDecode(c, &in, []string{"expected_revision", "idempotency_key"}); !ok {
		return
	}
	if e := h.service.Delete(c.Request.Context(), c.Param("roadmap_id"), in); e != nil {
		roadmapReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true})
}
