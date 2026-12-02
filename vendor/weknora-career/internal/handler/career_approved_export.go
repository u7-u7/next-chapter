package handler

import (
	"context"
	"errors"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerpdf"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

const approvedDOCXMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

type CareerApprovedExportHandler struct {
	service interfaces.CareerApprovedExportService
}

func NewCareerApprovedExportHandler(s interfaces.CareerApprovedExportService) *CareerApprovedExportHandler {
	return &CareerApprovedExportHandler{s}
}
func (h *CareerApprovedExportHandler) DOCX(c *gin.Context) {
	h.export(c, h.service.DOCX, approvedDOCXMIME, "approved-content-ordering.docx")
}
func (h *CareerApprovedExportHandler) PDF(c *gin.Context) {
	h.export(c, h.service.PDF, "application/pdf", "approved-content-new-layout.pdf")
}
func (h *CareerApprovedExportHandler) export(c *gin.Context, get func(context.Context, string, ...string) ([]byte, error), mime, filename string) {
	careerSourceHeaders(c)
	c.Header("X-Content-Type-Options", "nosniff")
	op, valid := proposalExpectedOperation(c)
	if !valid || !proposalReviewQuery(c, "expected_operation") || c.Request.URL.ForceQuery && c.Request.URL.RawQuery == "" {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	payload, err := get(c.Request.Context(), c.Param("approved_id"), op)
	if err != nil {
		switch {
		case errors.Is(err, careerpdf.ErrUnsupportedGlyph):
			compositionReply(c, 0, nil, apperrors.NewValidationError("Unsupported PDF character").WithDetails(map[string]any{"reason": careerpdf.UnsupportedGlyphCode}))
		case errors.Is(err, careerdocx.ErrLineEnding):
			compositionReply(c, 0, nil, apperrors.NewValidationError("Unsupported source line endings").WithDetails(map[string]any{"reason": careerdocx.UnsupportedLineEndingsCode}))
		case errors.Is(err, careerdocx.ErrInvalid), errors.Is(err, careerdocx.ErrLimit):
			compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		default:
			careerError(c, err)
		}
		return
	}
	// Do not send attachment headers or any file bytes before final authorization.
	if op == types.CareerGenerationRewrite && mime == approvedDOCXMIME {
		filename = "approved-content-rewritten.docx"
	}
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Data(http.StatusOK, mime, payload)
}
func (h *CareerApprovedExportHandler) TextPreview(c *gin.Context) {
	careerSourceHeaders(c)
	op, valid := proposalExpectedOperation(c)
	if !valid || !proposalReviewQuery(c, "expected_operation") {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	v, e := h.service.TextPreview(c.Request.Context(), c.Param("approved_id"), op)
	compositionReply(c, http.StatusOK, v, e)
}
