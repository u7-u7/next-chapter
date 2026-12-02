package handler

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerpdf"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

type approvedExportDouble struct {
	calls int
	err   error
}

func (s *approvedExportDouble) DOCX(context.Context, string, ...string) ([]byte, error) {
	s.calls++
	return []byte("synthetic-docx"), s.err
}
func (s *approvedExportDouble) PDF(ctx context.Context, id string, operations ...string) ([]byte, error) {
	return s.DOCX(ctx, id)
}
func (s *approvedExportDouble) TextPreview(context.Context, string, ...string) (*types.CareerApprovedTextView, error) {
	s.calls++
	return &types.CareerApprovedTextView{}, s.err
}
func exportHTTP(s *approvedExportDouble, query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/approved-versions/:approved_id/export.docx", NewCareerApprovedExportHandler(s).DOCX)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/approved-versions/"+uuid.NewString()+"/export.docx"+query, nil))
	return out
}
func TestCareerApprovedExportHTTPHeadersAndNoPartialFiles(t *testing.T) {
	s := &approvedExportDouble{}
	out := exportHTTP(s, "")
	require.Equal(t, 200, out.Code)
	require.Equal(t, approvedDOCXMIME, out.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="approved-content-ordering.docx"`, out.Header().Get("Content-Disposition"))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
	for _, tc := range []struct {
		err  error
		code int
	}{{types.ErrCareerForbidden, 403}, {types.ErrCareerNotFound, 404}, {types.ErrCareerConflict, 409}, {careerdocx.ErrLineEnding, 422}, {careerdocx.ErrInvalid, 422}, {errors.New("SECRET source value"), 503}} {
		s := &approvedExportDouble{err: tc.err}
		out := exportHTTP(s, "")
		require.Equal(t, tc.code, out.Code)
		require.Empty(t, out.Header().Get("Content-Disposition"))
		require.NotContains(t, out.Body.String(), "synthetic-docx")
		require.NotContains(t, out.Body.String(), "SECRET")
		if tc.err == careerdocx.ErrLineEnding {
			require.Contains(t, out.Body.String(), "unsupported_line_endings")
		}
	}
	for _, q := range []string{"?", "?x=1", "?x=%ZZ", "?revision=1"} {
		s := &approvedExportDouble{}
		out := exportHTTP(s, q)
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
	}
}

func TestCareerApprovedPDFHTTPHeadersAndErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err    error
		status int
	}{{nil, 200}, {careerpdf.ErrUnsupportedGlyph, 422}, {careerdocx.ErrLimit, 422}, {types.ErrCareerNotFound, 404}} {
		s := &approvedExportDouble{err: tc.err}
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/:approved_id/export.pdf", NewCareerApprovedExportHandler(s).PDF)
		for _, query := range []string{"", "?", "?owner=other"} {
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest("GET", "/"+uuid.NewString()+"/export.pdf"+query, nil))
			status := tc.status
			if query != "" {
				status = 422
			}
			require.Equal(t, status, out.Code)
			require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
			require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
			if status == 200 {
				require.Equal(t, "application/pdf", out.Header().Get("Content-Type"))
				require.Equal(t, `attachment; filename="approved-content-new-layout.pdf"`, out.Header().Get("Content-Disposition"))
			} else {
				require.Empty(t, out.Header().Get("Content-Disposition"))
				require.NotContains(t, out.Body.String(), "synthetic-docx")
			}
			if tc.err == careerpdf.ErrUnsupportedGlyph && query == "" {
				require.Contains(t, out.Body.String(), "unsupported_pdf_character")
			}
		}
	}
}
