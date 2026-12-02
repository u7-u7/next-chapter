package handler

import (
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
)

type CareerSourceTextHandler struct {
	service interfaces.CareerSourceTextExportService
}

func NewCareerSourceTextHandler(s interfaces.CareerSourceTextExportService) *CareerSourceTextHandler {
	return &CareerSourceTextHandler{s}
}
func (h *CareerSourceTextHandler) DOCX(c *gin.Context) {
	careerSourceHeaders(c)
	c.Header("X-Content-Type-Options", "nosniff")
	invalid := c.Request.URL.RawQuery != "" || c.Request.URL.ForceQuery || c.Request.ContentLength > 0
	if !invalid && c.Request.Body != nil && c.Request.Body != http.NoBody {
		b, err := io.ReadAll(io.LimitReader(c.Request.Body, 1))
		invalid = err != nil || len(b) != 0
	}
	if invalid {
		compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		return
	}
	payload, err := h.service.DOCX(c.Request.Context(), c.Param("run_id"))
	if err != nil {
		switch {
		case errors.Is(err, careerdocx.ErrLineEnding):
			compositionReply(c, 0, nil, apperrors.NewValidationError("Unsupported source line endings").WithDetails(map[string]any{"reason": careerdocx.UnsupportedLineEndingsCode}))
		case errors.Is(err, careerdocx.ErrSourceTextInvalid), errors.Is(err, careerdocx.ErrSourceTextLimit):
			compositionReply(c, 0, nil, types.ErrCareerCompositionInvalid)
		default:
			careerError(c, err)
		}
		return
	}
	c.Header("Content-Disposition", `attachment; filename="extracted-source-text.docx"`)
	c.Data(http.StatusOK, approvedDOCXMIME, payload)
}
