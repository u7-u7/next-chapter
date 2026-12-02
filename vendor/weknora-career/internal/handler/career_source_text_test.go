package handler

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type sourceTextExportDouble struct {
	calls int
	err   error
}

func (s *sourceTextExportDouble) DOCX(context.Context, string) ([]byte, error) {
	s.calls++
	return []byte("synthetic-docx"), s.err
}
func sourceTextHTTP(s *sourceTextExportDouble, query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/extractions/:run_id/text.docx", NewCareerSourceTextHandler(s).DOCX)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/extractions/"+uuid.NewString()+"/text.docx"+query, nil))
	return out
}
func TestCareerSourceTextHTTPHeadersAndNoPartialFiles(t *testing.T) {
	s := &sourceTextExportDouble{}
	out := sourceTextHTTP(s, "")
	require.Equal(t, 200, out.Code)
	require.Equal(t, approvedDOCXMIME, out.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="extracted-source-text.docx"`, out.Header().Get("Content-Disposition"))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
	for _, tc := range []struct {
		err  error
		code int
	}{{types.ErrCareerForbidden, 403}, {types.ErrCareerNotFound, 404}, {types.ErrCareerConflict, 409}, {careerdocx.ErrLineEnding, 422}, {careerdocx.ErrSourceTextInvalid, 422}, {errors.New("SECRET source value"), 503}} {
		s := &sourceTextExportDouble{err: tc.err}
		out := sourceTextHTTP(s, "")
		require.Equal(t, tc.code, out.Code)
		require.Empty(t, out.Header().Get("Content-Disposition"))
		require.NotContains(t, out.Body.String(), "synthetic-docx")
		require.NotContains(t, out.Body.String(), "SECRET")
		if tc.err == careerdocx.ErrLineEnding {
			require.Contains(t, out.Body.String(), "unsupported_line_endings")
		}
	}
	for _, q := range []string{"?", "?x=1", "?x=%ZZ", "?revision=1"} {
		s := &sourceTextExportDouble{}
		out := sourceTextHTTP(s, q)
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
	}
}

func TestCareerSourceTextHTTPRejectsGETBody(t *testing.T) {
	for _, unknownLength := range []bool{false, true} {
		s := &sourceTextExportDouble{}
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/extractions/:run_id/text.docx", NewCareerSourceTextHandler(s).DOCX)
		req := httptest.NewRequest("GET", "/extractions/"+uuid.NewString()+"/text.docx", strings.NewReader(" "))
		if unknownLength {
			req.ContentLength = -1
		}
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
		require.Empty(t, out.Header().Get("Content-Disposition"))
	}
}
