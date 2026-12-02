package router

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

// Hook delegates both reads to the real PG repository. It deletes the real
// source after bytes were rendered but immediately before final authorization.
type sourceTextDeleteBetweenReads struct {
	inner  interfaces.CareerSourceTextRepository
	calls  int
	remove func()
}

func (r *sourceTextDeleteBetweenReads) Snapshot(ctx context.Context, id string) (*types.CareerSourceTextSnapshot, error) {
	r.calls++
	if r.calls == 2 {
		r.remove()
	}
	return r.inner.Snapshot(ctx, id)
}
func sourceTextHTTPRouter(repo interfaces.CareerSourceTextRepository) *gin.Engine {
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/extractions/:run_id/text.docx", handler.NewCareerSourceTextHandler(service.NewCareerSourceTextExportService(repo)).DOCX)
	return r
}
func exerciseSourceTextHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, runID, expected string, remove func()) func() {
	t.Helper()
	repo := repository.NewCareerSourceTextRepository(db)
	r := sourceTextHTTPRouter(repo)
	path := "/extractions/" + runID + "/text.docx"
	get := func(router *gin.Engine, ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil).WithContext(ctx))
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		return w
	}
	w := get(r, alice)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", w.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="extracted-source-text.docx"`, w.Header().Get("Content-Disposition"))
	decoded, _ := decodeSourceTextHTTPBody(t, w.Body.Bytes())
	require.Equal(t, expected, decoded)
	denied := get(r, bob)
	require.Equal(t, 404, denied.Code)
	require.Empty(t, denied.Header().Get("Content-Disposition"))
	require.NotContains(t, denied.Body.String(), expected)
	return func() {
		hooked := &sourceTextDeleteBetweenReads{inner: repo, remove: remove}
		out := get(sourceTextHTTPRouter(hooked), alice)
		require.Equal(t, 2, hooked.calls)
		require.Equal(t, 404, out.Code, out.Body.String())
		require.Empty(t, out.Header().Get("Content-Disposition"))
		require.NotContains(t, out.Body.String(), "PK\x03\x04")
		after := get(r, alice)
		require.Equal(t, 404, after.Code)
		require.Empty(t, after.Header().Get("Content-Disposition"))
	}
}
func decodeSourceTextHTTPBody(t *testing.T, payload []byte) (string, map[string][]byte) {
	t.Helper()
	z, e := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	require.NoError(t, e)
	parts := map[string][]byte{}
	for _, f := range z.File {
		require.NotContains(t, parts, f.Name)
		r, e := f.Open()
		require.NoError(t, e)
		b, e := io.ReadAll(r)
		require.NoError(t, e)
		require.NoError(t, r.Close())
		parts[f.Name] = b
	}
	require.Len(t, parts, 5)
	d := xml.NewDecoder(bytes.NewReader(parts["word/document.xml"]))
	var out strings.Builder
	const ns = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	sdt, content, textNode, marked := false, false, false, false
	count := 0
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		require.NoError(t, e)
		switch v := tok.(type) {
		case xml.StartElement:
			if v.Name.Space != ns {
				continue
			}
			switch v.Name.Local {
			case "sdt":
				require.False(t, sdt)
				sdt = true
				marked = false
			case "tag":
				if sdt {
					for _, a := range v.Attr {
						if a.Name.Space == ns && a.Name.Local == "val" && a.Value == careerdocx.SourceTextBodyTag {
							marked = true
							count++
						}
					}
				}
			case "sdtContent":
				require.True(t, marked)
				content = true
			case "t":
				if content {
					textNode = true
					found := false
					for _, a := range v.Attr {
						if a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" && a.Value == "preserve" {
							found = true
						}
					}
					require.True(t, found)
				}
			case "br":
				if content {
					out.WriteByte('\n')
				}
			case "tab":
				if content {
					out.WriteByte('\t')
				}
			}
		case xml.EndElement:
			if v.Name.Space == ns {
				switch v.Name.Local {
				case "sdt":
					sdt = false
				case "sdtContent":
					content = false
				case "t":
					textNode = false
				}
			}
		case xml.CharData:
			if content && textNode {
				out.Write([]byte(v))
			}
		}
	}
	require.Equal(t, 1, count)
	return out.String(), parts
}
