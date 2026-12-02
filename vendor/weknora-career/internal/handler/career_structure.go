package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerStructureHandler struct {
	service interfaces.CareerStructureService
}

func NewCareerStructureHandler(service interfaces.CareerStructureService) *CareerStructureHandler {
	return &CareerStructureHandler{service: service}
}
func (h *CareerStructureHandler) GenerateResume(c *gin.Context) { h.generate(c, types.CareerResume) }
func (h *CareerStructureHandler) GenerateJob(c *gin.Context)    { h.generate(c, types.CareerJob) }
func (h *CareerStructureHandler) DiagnoseResume(c *gin.Context) {
	careerSourceHeaders(c)
	var input types.CareerResumeDiagnosisWrite
	raw, ok := structureDecode(c, &input, 4096)
	if !ok {
		return
	}
	valid := structureKeys(raw, "extraction_run_id", "review") && structureRequired(raw, "extraction_run_id")
	if value, present := raw["review"]; present {
		var pin map[string]json.RawMessage
		valid = valid && structureRequired(raw, "review") && json.Unmarshal(value, &pin) == nil && structureKeys(pin, "structure_id", "revision") && structureRequired(pin, "structure_id") && structureRequired(pin, "revision")
	}
	if !valid {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return
	}
	value, e := h.service.Diagnose(c.Request.Context(), c.Param("id"), c.Param("version_id"), input)
	structureReply(c, http.StatusOK, value, e)
}
func (h *CareerStructureHandler) generate(c *gin.Context, kind string) {
	careerSourceHeaders(c)
	var input types.CareerStructureCreateWrite
	raw, ok := structureDecode(c, &input, 64*1024)
	if !ok {
		return
	}
	if !structureKeys(raw, "idempotency_key", "extraction_run_id") || !structureRequired(raw, "idempotency_key") || (kind == types.CareerResume && !structureRequired(raw, "extraction_run_id")) || (raw["extraction_run_id"] != nil && !structureRequired(raw, "extraction_run_id")) {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return
	}
	value, err := h.service.Generate(c.Request.Context(), kind, c.Param("id"), c.Param("version_id"), input)
	structureReply(c, http.StatusCreated, value, err)
}
func (h *CareerStructureHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	revision, err := careerIntegerQuery(c, "revision", 0)
	if err == nil {
		if _, present := c.Request.URL.Query()["revision"]; present && revision < 1 {
			err = types.ErrCareerStructureInvalid
		}
	}
	if err != nil {
		structureReply(c, 0, nil, err)
		return
	}
	value, err := h.service.Get(c.Request.Context(), c.Param("structure_id"), int(revision))
	structureReply(c, http.StatusOK, value, err)
}
func (h *CareerStructureHandler) Review(c *gin.Context) {
	careerSourceHeaders(c)
	var input types.CareerStructureReviewWrite
	raw, ok := structureDecode(c, &input, types.CareerStructureMaxSnapshotBytes)
	if !ok {
		return
	}
	if !structureReviewShape(raw) {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return
	}
	value, err := h.service.Review(c.Request.Context(), c.Param("structure_id"), input)
	structureReply(c, http.StatusOK, value, err)
}
func (h *CareerStructureHandler) ListResumes(c *gin.Context) { h.list(c, types.CareerResume) }
func (h *CareerStructureHandler) ListJobs(c *gin.Context)    { h.list(c, types.CareerJob) }
func structurePage(c *gin.Context) (int, int, error) {
	limit, err := careerIntegerQuery(c, "limit", 20)
	if err != nil {
		return 0, 0, err
	}
	offset, err := careerIntegerQuery(c, "offset", 0)
	return int(limit), int(offset), err
}
func (h *CareerStructureHandler) list(c *gin.Context, kind string) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil {
		structureReply(c, 0, nil, err)
		return
	}
	rows, total, err := h.service.List(c.Request.Context(), kind, c.Param("id"), c.Param("version_id"), limit, offset)
	if err != nil {
		structureReply(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerStructureHandler) Revisions(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil {
		structureReply(c, 0, nil, err)
		return
	}
	rows, total, err := h.service.Revisions(c.Request.Context(), c.Param("structure_id"), limit, offset)
	if err != nil {
		structureReply(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func structureReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, types.ErrCareerResumeDiagnosisLimit):
		err = apperrors.NewValidationError("Resume diagnosis resource limit exceeded").WithDetails(map[string]any{"reason": "diagnosis_capacity_exceeded", "max_findings": types.CareerResumeDiagnosisMaxFindings, "max_response_bytes": types.CareerStructureMaxSnapshotBytes})
	case errors.Is(err, types.ErrCareerStructureInvalid):
		err = apperrors.NewValidationError("Invalid structured review input")
	case errors.Is(err, types.ErrCareerStructureLimit):
		err = apperrors.NewValidationError("Structured review resource limit exceeded").WithDetails(map[string]any{"reason": "structure_capacity_exceeded", "max_claims": types.CareerStructureMaxClaims, "max_revisions": types.CareerStructureMaxRevisions, "max_sets_per_version": types.CareerStructureMaxSetsPerVersion, "max_snapshot_bytes": types.CareerStructureMaxSnapshotBytes, "max_owner_bytes": types.CareerStructureMaxOwnerBytes})
	}
	var validation *apperrors.AppError
	if errors.As(err, &validation) && validation.Code == apperrors.ErrValidation && validation.HTTPCode == http.StatusBadRequest {
		copy := *validation
		copy.HTTPCode = http.StatusUnprocessableEntity
		err = &copy
	}
	careerReply(c, status, value, err)
}
func structureRequired(raw map[string]json.RawMessage, key string) bool {
	v, ok := raw[key]
	return ok && !bytes.Equal(bytes.TrimSpace(v), []byte("null"))
}
func structureKeys(raw map[string]json.RawMessage, keys ...string) bool {
	allowed := make(map[string]bool, len(keys))
	for _, key := range keys {
		allowed[key] = true
	}
	for key := range raw {
		if !allowed[key] {
			return false
		}
	}
	return true
}
func structureReviewShape(raw map[string]json.RawMessage) bool {
	if !structureKeys(raw, "expected_revision", "claims") || !structureRequired(raw, "expected_revision") || !structureRequired(raw, "claims") {
		return false
	}
	var claims []map[string]json.RawMessage
	if json.Unmarshal(raw["claims"], &claims) != nil || claims == nil {
		return false
	}
	for _, claim := range claims {
		if !structureKeys(claim, "id", "group_id", "kind", "field", "value", "status", "evidence") {
			return false
		}
		for _, key := range []string{"id", "group_id", "kind", "field", "value", "status", "evidence"} {
			if !structureRequired(claim, key) {
				return false
			}
		}
		var evidence []map[string]json.RawMessage
		if json.Unmarshal(claim["evidence"], &evidence) != nil || evidence == nil {
			return false
		}
		for _, item := range evidence {
			if !structureKeys(item, "start", "end") || !structureRequired(item, "start") || !structureRequired(item, "end") {
				return false
			}
		}
	}
	return true
}

// Preserve exact Unicode anchors: encoding/json otherwise replaces lone UTF-16
// surrogates with U+FFFD and accepts duplicate keys with last-key-wins semantics.
// Actual valid U+FFFD remains allowed. No source/decoder error is echoed or logged.
func structureDecode(c *gin.Context, target any, max int64) (map[string]json.RawMessage, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, max))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			careerError(c, (&apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: http.StatusRequestEntityTooLarge, Message: "Structured review request exceeds its size limit"}).WithDetails(map[string]string{"reason": "request_too_large"}))
		} else {
			structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		}
		return nil, false
	}
	if !structureUnicode(body) || !structureUniqueJSON(body) {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return nil, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil || raw == nil {
		structureReply(c, 0, nil, types.ErrCareerStructureInvalid)
		return nil, false
	}
	return raw, true
}
func structureUnicode(body []byte) bool {
	if !utf8.Valid(body) {
		return false
	}
	inString := false
	for i := 0; i < len(body); i++ {
		if body[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || body[i] != '\\' {
			continue
		}
		i++
		if i >= len(body) {
			return false
		}
		if body[i] != 'u' {
			continue
		}
		if i+4 >= len(body) {
			return false
		}
		value, err := strconv.ParseUint(string(body[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if value >= 0xDC00 && value <= 0xDFFF {
			return false
		}
		if value >= 0xD800 && value <= 0xDBFF {
			if i+6 >= len(body) || body[i+1] != '\\' || body[i+2] != 'u' {
				return false
			}
			low, err := strconv.ParseUint(string(body[i+3:i+7]), 16, 16)
			if err != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return !inString
}
func structureUniqueJSON(body []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var walk func(int) bool
	walk = func(depth int) bool {
		if depth > 32 {
			return false
		}
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return false
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return false
				}
				seen[name] = true
				if !walk(depth + 1) {
					return false
				}
			}
			end, err := decoder.Token()
			return err == nil && end == json.Delim('}')
		case '[':
			for decoder.More() {
				if !walk(depth + 1) {
					return false
				}
			}
			end, err := decoder.Token()
			return err == nil && end == json.Delim(']')
		default:
			return false
		}
	}
	if !walk(0) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}
