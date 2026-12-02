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

type CareerEvaluationHandler struct {
	service interfaces.CareerEvaluationService
}

func NewCareerEvaluationHandler(s interfaces.CareerEvaluationService) *CareerEvaluationHandler {
	return &CareerEvaluationHandler{service: s}
}
func evaluationReply(c *gin.Context, status int, v any, err error) {
	if errors.Is(err, types.ErrCareerEvaluationInvalid) {
		e := apperrors.NewValidationError("Invalid private evaluation request")
		e.HTTPCode = http.StatusUnprocessableEntity
		err = e
	} else if errors.Is(err, types.ErrCareerEvaluationLimit) {
		e := apperrors.NewValidationError("Private evaluation capacity exceeded")
		e.HTTPCode = http.StatusConflict
		err = e.WithDetails(map[string]any{"reason": "evaluation_capacity_exceeded"})
	}
	careerReply(c, status, v, err)
}
func evaluationBad(c *gin.Context) { evaluationReply(c, 0, nil, types.ErrCareerEvaluationInvalid) }
func evaluationDecode(c *gin.Context, target any, keys []string, optional ...string) (map[string]json.RawMessage, bool) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return nil, false
	}
	raw, ok := structureDecode(c, target, types.CareerEvaluationMaxRequestBytes)
	if !ok {
		return nil, false
	}
	allowed := append(append([]string{}, keys...), optional...)
	if !applicationShape(raw, allowed, keys, nil, nil) {
		evaluationBad(c)
		return nil, false
	}
	return raw, true
}
func evaluationDatasetShape(raw map[string]json.RawMessage) bool {
	if !roadmapArray(raw["evidence"], evaluationEvidenceShape) {
		return false
	}
	return roadmapArray(raw["cases"], func(v json.RawMessage) bool {
		if !roadmapObject(v, []string{"id", "question", "annotation_state", "relevant_evidence_ids", "reference_answer"}) {
			return false
		}
		var obj map[string]json.RawMessage
		_ = json.Unmarshal(v, &obj)
		return roadmapArray(obj["relevant_evidence_ids"], func(json.RawMessage) bool { return true })
	})
}

func evaluationEvidenceShape(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return false
	}
	kind := "document"
	if value, present := obj["source_kind"]; present {
		if json.Unmarshal(value, &kind) != nil || (kind != "document" && kind != "memory") {
			return false
		}
	}
	// Family-specific required keys also reject zero-valued fields from the other
	// family. A memory is never represented by an invented document or rune span.
	if kind == "memory" {
		keys := []string{"id", "source_kind", "memory_ref"}
		return applicationShape(obj, keys, keys, nil, nil) &&
			roadmapObject(obj["memory_ref"], []string{"memory_id", "revision"})
	}
	required := []string{"id", "document_kind", "document_id", "version_id", "start", "end"}
	allowed := append(append([]string{}, required...), "extraction_run_id", "source_kind")
	return applicationShape(obj, allowed, required, nil, nil)
}
func evaluationObservationShape(raw map[string]json.RawMessage) bool {
	return roadmapArray(raw["cases"], func(v json.RawMessage) bool {
		var obj map[string]json.RawMessage
		if json.Unmarshal(v, &obj) != nil {
			return false
		}
		keys := []string{"case_id", "state", "reason", "retrieved_evidence_ids", "answer", "citations", "reported_latency_ms"}
		if _, present := obj["reported_latency_ms"]; !present {
			return false
		}
		if !applicationShape(obj, append(keys, "generated_review"), keys[:len(keys)-1], []string{"reported_latency_ms"}, nil) {
			return false
		}
		if review, present := obj["generated_review"]; present {
			if !roadmapObject(review, []string{"answer_id", "support"}) {
				return false
			}
			var fields map[string]json.RawMessage
			_ = json.Unmarshal(review, &fields)
			if !roadmapArray(fields["support"], func(json.RawMessage) bool { return true }) {
				return false
			}
		}
		if !roadmapArray(obj["retrieved_evidence_ids"], func(json.RawMessage) bool { return true }) {
			return false
		}
		return roadmapArray(obj["citations"], func(v json.RawMessage) bool {
			return roadmapObject(v, []string{"answer_start", "answer_end", "evidence_id", "support"})
		})
	})
}

var evaluationContentKeys = []string{"title", "evidence", "cases"}

func (h *CareerEvaluationHandler) Create(c *gin.Context) {
	var in types.CareerEvaluationDatasetCreateWrite
	keys := append(append([]string{}, evaluationContentKeys...), "explicit_confirm", "idempotency_key")
	raw, ok := evaluationDecode(c, &in, keys)
	if !ok {
		return
	}
	if !in.ExplicitConfirm || !evaluationDatasetShape(raw) {
		evaluationBad(c)
		return
	}
	v, e := h.service.Create(c.Request.Context(), in)
	evaluationReply(c, 201, v, e)
}
func (h *CareerEvaluationHandler) Edit(c *gin.Context) {
	var in types.CareerEvaluationDatasetEditWrite
	keys := append(append([]string{}, evaluationContentKeys...), "expected_revision", "explicit_confirm", "idempotency_key")
	raw, ok := evaluationDecode(c, &in, keys)
	if !ok {
		return
	}
	if !in.ExplicitConfirm || !evaluationDatasetShape(raw) {
		evaluationBad(c)
		return
	}
	v, e := h.service.Edit(c.Request.Context(), c.Param("dataset_id"), in)
	evaluationReply(c, 200, v, e)
}
func (h *CareerEvaluationHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c, "revision") {
		evaluationBad(c)
		return
	}
	revision := int64(0)
	if value, ok := c.GetQuery("revision"); ok {
		n, e := strconv.ParseInt(value, 10, 64)
		if e != nil || n < 1 || n > types.CareerEvaluationMaxRevisions || strconv.FormatInt(n, 10) != value {
			evaluationBad(c)
			return
		}
		revision = n
	}
	v, e := h.service.Get(c.Request.Context(), c.Param("dataset_id"), revision)
	evaluationReply(c, 200, v, e)
}
func evaluationPaging(c *gin.Context) (int, int, bool) {
	careerSourceHeaders(c)
	l, o, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") || l < 1 || l > 100 || o < 0 || o > 10000 {
		evaluationBad(c)
		return 0, 0, false
	}
	return l, o, true
}
func (h *CareerEvaluationHandler) List(c *gin.Context) {
	l, o, ok := evaluationPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.List(c.Request.Context(), l, o)
	if e != nil {
		evaluationReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerEvaluationDatasetSummary{}
	}
	evaluationReply(c, 200, gin.H{"items": rows, "total": total, "limit": l, "offset": o}, nil)
}
func (h *CareerEvaluationHandler) Revisions(c *gin.Context) {
	l, o, ok := evaluationPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.Revisions(c.Request.Context(), c.Param("dataset_id"), l, o)
	if e != nil {
		evaluationReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerEvaluationRevisionSummary{}
	}
	evaluationReply(c, 200, gin.H{"items": rows, "total": total, "limit": l, "offset": o}, nil)
}
func (h *CareerEvaluationHandler) Delete(c *gin.Context) {
	var in types.CareerEvaluationDatasetDeleteWrite
	if _, ok := evaluationDecode(c, &in, []string{"expected_revision", "idempotency_key"}); !ok {
		return
	}
	if e := h.service.Delete(c.Request.Context(), c.Param("dataset_id"), in); e != nil {
		evaluationReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true})
}
func (h *CareerEvaluationHandler) ImportObservation(c *gin.Context) {
	var in types.CareerEvaluationObservationWrite
	raw, ok := evaluationDecode(c, &in, []string{"dataset_revision", "k", "provider_label", "cases", "explicit_confirm", "idempotency_key"}, "retrieval_ref")
	if !ok {
		return
	}
	if !in.ExplicitConfirm || !evaluationObservationShape(raw) {
		evaluationBad(c)
		return
	}
	if ref, present := raw["retrieval_ref"]; present && !roadmapObject(ref, []string{"run_id", "arm"}) {
		evaluationBad(c)
		return
	}
	v, e := h.service.ImportObservation(c.Request.Context(), c.Param("dataset_id"), in)
	evaluationReply(c, 201, v, e)
}
func (h *CareerEvaluationHandler) GetObservation(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, e := h.service.GetObservation(c.Request.Context(), c.Param("dataset_id"), c.Param("observation_id"))
	evaluationReply(c, 200, v, e)
}
func (h *CareerEvaluationHandler) GetPairedReplay(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		evaluationBad(c)
		return
	}
	v, e := h.service.GetPairedReplay(c.Request.Context(), c.Param("dataset_id"), c.Param("native_id"), c.Param("openviking_id"))
	evaluationReply(c, 200, v, e)
}
func (h *CareerEvaluationHandler) ListObservations(c *gin.Context) {
	l, o, ok := evaluationPaging(c)
	if !ok {
		return
	}
	rows, total, e := h.service.ListObservations(c.Request.Context(), c.Param("dataset_id"), l, o)
	if e != nil {
		evaluationReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerEvaluationObservationSummary{}
	}
	evaluationReply(c, 200, gin.H{"items": rows, "total": total, "limit": l, "offset": o}, nil)
}
func (h *CareerEvaluationHandler) DeleteObservation(c *gin.Context) {
	var in types.CareerEvaluationObservationDeleteWrite
	if _, ok := evaluationDecode(c, &in, []string{"idempotency_key"}); !ok {
		return
	}
	if e := h.service.DeleteObservation(c.Request.Context(), c.Param("dataset_id"), c.Param("observation_id"), in); e != nil {
		evaluationReply(c, 0, nil, e)
		return
	}
	c.JSON(200, gin.H{"success": true})
}
