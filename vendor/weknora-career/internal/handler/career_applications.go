package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerApplicationHandler struct {
	service interfaces.CareerApplicationService
}

func NewCareerApplicationHandler(s interfaces.CareerApplicationService) *CareerApplicationHandler {
	return &CareerApplicationHandler{s}
}
func applicationReply(c *gin.Context, status int, v any, e error) {
	if errors.Is(e, types.ErrCareerApplicationInvalid) || errors.Is(e, types.ErrCareerApplicationLimit) {
		a := apperrors.NewValidationError("Invalid private application request")
		a.HTTPCode = http.StatusUnprocessableEntity
		if errors.Is(e, types.ErrCareerApplicationLimit) {
			a = a.WithDetails(map[string]any{"reason": "application_capacity_exceeded"})
		}
		e = a
	}
	careerReply(c, status, v, e)
}
func applicationQuery(c *gin.Context, allowed ...string) bool {
	q, e := url.ParseQuery(c.Request.URL.RawQuery)
	if e != nil {
		return false
	}
	for key, values := range q {
		found := false
		for _, k := range allowed {
			if key == k {
				found = true
			}
		}
		if !found || len(values) != 1 || values[0] == "" {
			return false
		}
	}
	return len(allowed) > 0 || (!c.Request.URL.ForceQuery && c.Request.URL.RawQuery == "")
}
func applicationBad(c *gin.Context) { applicationReply(c, 0, nil, types.ErrCareerApplicationInvalid) }
func (h *CareerApplicationHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	l, o, e := structurePage(c)
	if e != nil || !applicationQuery(c, "stage", "limit", "offset") {
		applicationBad(c)
		return
	}
	rows, total, e := h.service.List(c.Request.Context(), c.Query("stage"), l, o)
	if e != nil {
		applicationReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerApplicationHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		applicationBad(c)
		return
	}
	v, e := h.service.Get(c.Request.Context(), c.Param("application_id"))
	applicationReply(c, 200, v, e)
}

var applicationTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-5][0-9](\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func applicationShape(raw map[string]json.RawMessage, allowed, required, nullable, times []string) bool {
	if !structureKeys(raw, allowed...) {
		return false
	}
	for _, k := range required {
		if !structureRequired(raw, k) {
			return false
		}
	}
	for k, v := range raw {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			ok := false
			for _, n := range nullable {
				if n == k {
					ok = true
				}
			}
			if !ok {
				return false
			}
		}
	}
	for _, k := range times {
		v, ok := raw[k]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			continue
		}
		var s string
		if json.Unmarshal(v, &s) != nil || !applicationTimestamp.MatchString(s) {
			return false
		}
	}
	return true
}
func applicationWriteShape(raw map[string]json.RawMessage, create bool) bool {
	key := "expected_revision"
	if create {
		key = "idempotency_key"
	}
	return applicationShape(raw, []string{"company", "role", "city", "notes", "stage", "applied_at", key}, []string{"company", "role", "stage", key}, []string{"applied_at"}, []string{"applied_at"})
}
func applicationItemShape(raw map[string]json.RawMessage, create bool) bool {
	key := "expected_revision"
	if create {
		key = "idempotency_key"
	}
	if !applicationShape(raw, []string{"kind", "title", "notes", "interview", "offer", "todo", key}, []string{"kind", "title", key}, []string{"interview", "offer", "todo"}, nil) {
		return false
	}
	var kind string
	if json.Unmarshal(raw["kind"], &kind) != nil {
		return false
	}
	if kind != "interview" && kind != "offer" && kind != "todo" {
		return false
	}
	for _, other := range []string{"interview", "offer", "todo"} {
		if other != kind {
			if value, exists := raw[other]; exists && !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return false
			}
		}
	}
	if !structureRequired(raw, kind) {
		return false
	}
	var nested map[string]json.RawMessage
	if json.Unmarshal(raw[kind], &nested) != nil {
		return false
	}
	switch kind {
	case "interview":
		return applicationShape(nested, []string{"starts_at", "ends_at", "timezone", "location", "status"}, []string{"starts_at", "ends_at", "timezone", "status"}, nil, []string{"starts_at", "ends_at"})
	case "offer":
		return applicationShape(nested, []string{"details", "deadline", "status"}, []string{"status"}, []string{"deadline"}, []string{"deadline"})
	case "todo":
		return applicationShape(nested, []string{"due_at", "status"}, []string{"status"}, []string{"due_at"}, []string{"due_at"})
	}
	return false
}
func (h *CareerApplicationHandler) Create(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		applicationBad(c)
		return
	}
	var in struct {
		types.CareerApplicationFields
		IdempotencyKey string `json:"idempotency_key"`
	}
	raw, ok := structureDecode(c, &in, 65536)
	if !ok {
		return
	}
	if !applicationWriteShape(raw, true) {
		applicationBad(c)
		return
	}
	v, e := h.service.Create(c.Request.Context(), in.CareerApplicationFields, in.IdempotencyKey)
	applicationReply(c, 201, v, e)
}
func (h *CareerApplicationHandler) Update(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		applicationBad(c)
		return
	}
	var in struct {
		types.CareerApplicationFields
		ExpectedRevision int64 `json:"expected_revision"`
	}
	raw, ok := structureDecode(c, &in, 65536)
	if !ok {
		return
	}
	if !applicationWriteShape(raw, false) {
		applicationBad(c)
		return
	}
	v, e := h.service.Update(c.Request.Context(), c.Param("application_id"), in.ExpectedRevision, in.CareerApplicationFields)
	applicationReply(c, 200, v, e)
}
func applicationDeleteRevision(c *gin.Context) (int64, bool) {
	if !applicationQuery(c) {
		applicationBad(c)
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
		applicationBad(c)
		return 0, false
	}
	return in.ExpectedRevision, true
}
func (h *CareerApplicationHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	r, ok := applicationDeleteRevision(c)
	if !ok {
		return
	}
	e := h.service.Delete(c.Request.Context(), c.Param("application_id"), r)
	applicationReply(c, 200, nil, e)
}
func (h *CareerApplicationHandler) ListItems(c *gin.Context) {
	careerSourceHeaders(c)
	l, o, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") {
		applicationBad(c)
		return
	}
	v, total, e := h.service.ListItems(c.Request.Context(), c.Param("application_id"), l, o)
	if e != nil {
		applicationReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": v, "total": total})
}
func (h *CareerApplicationHandler) GetItem(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		applicationBad(c)
		return
	}
	v, e := h.service.GetItem(c.Request.Context(), c.Param("application_id"), c.Param("item_id"))
	applicationReply(c, 200, v, e)
}
func (h *CareerApplicationHandler) CreateItem(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		applicationBad(c)
		return
	}
	var in struct {
		types.CareerApplicationItemFields
		IdempotencyKey string `json:"idempotency_key"`
	}
	raw, ok := structureDecode(c, &in, 65536)
	if !ok {
		return
	}
	if !applicationItemShape(raw, true) {
		applicationBad(c)
		return
	}
	v, e := h.service.CreateItem(c.Request.Context(), c.Param("application_id"), in.CareerApplicationItemFields, in.IdempotencyKey)
	applicationReply(c, 201, v, e)
}
func (h *CareerApplicationHandler) UpdateItem(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		applicationBad(c)
		return
	}
	var in struct {
		types.CareerApplicationItemFields
		ExpectedRevision int64 `json:"expected_revision"`
	}
	raw, ok := structureDecode(c, &in, 65536)
	if !ok {
		return
	}
	if !applicationItemShape(raw, false) {
		applicationBad(c)
		return
	}
	v, e := h.service.UpdateItem(c.Request.Context(), c.Param("application_id"), c.Param("item_id"), in.ExpectedRevision, in.CareerApplicationItemFields)
	applicationReply(c, 200, v, e)
}
func (h *CareerApplicationHandler) DeleteItem(c *gin.Context) {
	careerSourceHeaders(c)
	r, ok := applicationDeleteRevision(c)
	if !ok {
		return
	}
	e := h.service.DeleteItem(c.Request.Context(), c.Param("application_id"), c.Param("item_id"), r)
	applicationReply(c, 200, nil, e)
}
func (h *CareerApplicationHandler) History(c *gin.Context) {
	careerSourceHeaders(c)
	l, o, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") {
		applicationBad(c)
		return
	}
	v, total, e := h.service.History(c.Request.Context(), c.Param("application_id"), l, o)
	if e != nil {
		applicationReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": v, "total": total})
}
