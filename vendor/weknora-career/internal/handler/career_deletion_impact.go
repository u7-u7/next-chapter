package handler

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
)

type CareerDeletionImpactHandler struct {
	service interfaces.CareerDeletionImpactService
}

func NewCareerDeletionImpactHandler(s interfaces.CareerDeletionImpactService) *CareerDeletionImpactHandler {
	return &CareerDeletionImpactHandler{s}
}
func careerReadBodyEmpty(c *gin.Context) bool {
	if c.Request.ContentLength > 0 {
		return false
	}
	if c.Request.Body == nil || c.Request.Body == http.NoBody {
		return true
	}
	b, e := io.ReadAll(io.LimitReader(c.Request.Body, 1))
	return e == nil && len(b) == 0
}
func (h *CareerDeletionImpactHandler) Preview(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in types.CareerDeletionPreviewWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	if !applicationShape(raw, []string{"target"}, []string{"target"}, nil, nil) || !roadmapObject(raw["target"], []string{"kind", "id", "expected_revision", "operation"}) {
		interviewBad(c)
		return
	}
	v, e := h.service.Preview(c.Request.Context(), in)
	interviewReply(c, 201, v, e)
}
func (h *CareerDeletionImpactHandler) GetPreview(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) || !careerReadBodyEmpty(c) {
		interviewBad(c)
		return
	}
	v, e := h.service.GetPreview(c.Request.Context(), c.Param("preview_id"))
	interviewReply(c, 200, v, e)
}
func (h *CareerDeletionImpactHandler) Apply(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		interviewBad(c)
		return
	}
	var in types.CareerDeletionApplyWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	keys := []string{"expected_digest", "explicit_cascade_consent", "idempotency_key"}
	if !applicationShape(raw, keys, keys, nil, nil) || !in.ExplicitCascadeConsent {
		interviewBad(c)
		return
	}
	v, e := h.service.Apply(c.Request.Context(), c.Param("preview_id"), in)
	interviewReply(c, 200, v, e)
}
