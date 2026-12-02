package handler

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/url"
)

type CareerProposalReviewHandler struct {
	service interfaces.CareerProposalReviewService
}

func NewCareerProposalReviewHandler(s interfaces.CareerProposalReviewService) *CareerProposalReviewHandler {
	return &CareerProposalReviewHandler{s}
}
func proposalReviewQuery(c *gin.Context, allowed ...string) bool {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		return false
	}
	for k := range query {
		found := false
		for _, v := range allowed {
			if k == v {
				found = true
			}
		}
		if !found || len(query[k]) != 1 {
			return false
		}
	}
	return true
}
func proposalExpectedOperation(c *gin.Context) (string, bool) {
	values, present := c.Request.URL.Query()["expected_operation"]
	if !present {
		return "", true
	}
	return c.Query("expected_operation"), len(values) == 1 && values[0] == types.CareerGenerationRewrite
}
func proposalExpectedOperationShape(raw map[string]json.RawMessage) bool {
	v, present := raw["expected_operation"]
	if !present {
		return true
	}
	var operation string
	return json.Unmarshal(v, &operation) == nil && operation == types.CareerGenerationRewrite
}
func (h *CareerProposalReviewHandler) Review(c *gin.Context) {
	careerSourceHeaders(c)
	revision, e := careerIntegerQuery(c, "revision", 0)
	_, explicit := c.Request.URL.Query()["revision"]
	op, valid := proposalExpectedOperation(c)
	if !proposalReviewQuery(c, "revision", "expected_operation") || !valid || e != nil || (explicit && (revision < 1 || revision > 50)) {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	v, e := h.service.Review(c.Request.Context(), c.Param("run_id"), int(revision), op)
	compositionReply(c, http.StatusOK, v, e)
}
func proposalReviewWriteShape(raw map[string]json.RawMessage) bool {
	if !structureKeys(raw, "expected_review_revision", "decisions", "expected_operation") || !proposalExpectedOperationShape(raw) || !structureRequired(raw, "expected_review_revision") || !structureRequired(raw, "decisions") {
		return false
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw["decisions"], &rows) != nil || len(rows) == 0 || len(rows) > types.CareerStructureMaxClaims {
		return false
	}
	for _, row := range rows {
		_, rewrite := raw["expected_operation"]
		if !structureKeys(row, "block_id", "status", "claim_id") || !structureRequired(row, "block_id") || !structureRequired(row, "status") {
			return false
		}
		if rewrite {
			if !structureRequired(row, "claim_id") {
				return false
			}
		} else if _, present := row["claim_id"]; present {
			return false
		}
	}
	return true
}
func (h *CareerProposalReviewHandler) SaveReview(c *gin.Context) {
	careerSourceHeaders(c)
	if !proposalReviewQuery(c) {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	var in types.CareerProposalReviewWrite
	raw, ok := structureDecode(c, &in, 65536)
	if !ok {
		return
	}
	if !proposalReviewWriteShape(raw) {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	v, e := h.service.SaveReview(c.Request.Context(), c.Param("run_id"), in)
	compositionReply(c, http.StatusOK, v, e)
}
func (h *CareerProposalReviewHandler) Approve(c *gin.Context) {
	careerSourceHeaders(c)
	if !proposalReviewQuery(c) {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	var in types.CareerProposalApproveWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	if !structureKeys(raw, "review_revision", "explicit_confirm", "idempotency_key", "expected_operation") || !proposalExpectedOperationShape(raw) || !structureRequired(raw, "review_revision") || !structureRequired(raw, "explicit_confirm") || !structureRequired(raw, "idempotency_key") {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	v, e := h.service.Approve(c.Request.Context(), c.Param("run_id"), in)
	compositionReply(c, http.StatusCreated, v, e)
}
func (h *CareerProposalReviewHandler) Approved(c *gin.Context) {
	careerSourceHeaders(c)
	op, valid := proposalExpectedOperation(c)
	if !proposalReviewQuery(c, "expected_operation") || !valid {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	v, e := h.service.Approved(c.Request.Context(), c.Param("approved_id"), op)
	compositionReply(c, http.StatusOK, v, e)
}
func (h *CareerProposalReviewHandler) ListApproved(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil || !proposalReviewQuery(c, "limit", "offset", "operation") {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	op := c.Query("operation")
	if _, present := c.Request.URL.Query()["operation"]; present && op != types.CareerGenerationRewrite && op != "all" {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	rows, total, e := h.service.ListApproved(c.Request.Context(), c.Param("composition_id"), limit, offset, op)
	if e != nil {
		compositionReply(c, 0, nil, e)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
