package router

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerpdf"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Reuses the real native parser/PG/consent/review chain, after a later review
// changed decisions. Downloads must still project the immutable approved text.
// No parser/model invocation or additional schema is created here.
func exerciseApprovedDOCXHTTP(t *testing.T, db *gorm.DB, alice, bob context.Context, id string, approved types.CareerProposalReviewView) {
	t.Helper()
	r := gin.New()
	// Match production order: privacy headers precede error/auth/role handlers,
	// so middleware denials cannot bypass the private attachment cache boundary.
	r.Use(middleware.CareerPrivacy())
	r.Use(middleware.ErrorHandler())
	enabled := true
	RegisterCareerApprovedExportRoutes(r.Group("/api/v1"), handler.NewCareerApprovedExportHandler(service.NewCareerApprovedExportService(repository.NewCareerApprovedPreviewRepository(db))), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	path := "/api/v1/career/approved-versions/" + id + "/export.docx"
	request := func(ctx context.Context, target string, status int) []byte {
		t.Helper()
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest("GET", target, nil).WithContext(ctx))
		require.Equal(t, status, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
		if status == 200 && strings.Contains(target, "/export.pdf") {
			require.Equal(t, "application/pdf", out.Header().Get("Content-Type"))
			require.Equal(t, `attachment; filename="approved-content-new-layout.pdf"`, out.Header().Get("Content-Disposition"))
		} else if status == 200 {
			require.Equal(t, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", out.Header().Get("Content-Type"))
			require.Equal(t, `attachment; filename="approved-content-ordering.docx"`, out.Header().Get("Content-Disposition"))
		} else {
			require.Empty(t, out.Header().Get("Content-Disposition"))
			require.False(t, bytes.HasPrefix(out.Body.Bytes(), []byte("PK")), "denial must not return ZIP bytes")
			require.False(t, bytes.HasPrefix(out.Body.Bytes(), []byte("%PDF-")), "denial must not return PDF bytes")
			require.NotEqual(t, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", out.Header().Get("Content-Type"))
			var errorBody map[string]any
			require.NoError(t, json.Unmarshal(out.Body.Bytes(), &errorBody), "denial must contain JSON only, no trailing attachment")
			for _, g := range approved.Groups {
				for _, claim := range g.Members {
					require.NotContains(t, out.Body.String(), claim.Value)
				}
			}
		}
		return append([]byte(nil), out.Body.Bytes()...)
	}
	payload := request(alice, path, 200)
	require.NotEmpty(t, payload)
	require.LessOrEqual(t, len(payload), careerdocx.MaxOutputBytes)
	require.Equal(t, payload, request(alice, path, 200), "same approved history must export deterministically")
	// Expected text is derived independently from the previously approved HTTP
	// review, never from the export service or its repository projection.
	groups := map[string]types.CareerCompositionGroup{}
	for _, g := range approved.Groups {
		groups[g.ID] = g
	}
	expected := []string{careerdocx.Title, careerdocx.Notice}
	for _, blockID := range approved.AfterOrder {
		g, ok := groups[blockID]
		require.True(t, ok)
		for _, claim := range g.Members {
			require.Equal(t, "confirmed", claim.Status)
			expected = append(expected, claim.Value)
		}
	}
	require.Equal(t, expected, approvedDOCXParagraphs(t, payload), "exact source values, whitespace, newlines and approved block order; no JD/IDs/evidence added")
	pdfPath := strings.TrimSuffix(path, "docx") + "pdf"
	pdfPayload := request(alice, pdfPath, 200)
	require.True(t, bytes.HasPrefix(pdfPayload, []byte("%PDF-")))
	require.LessOrEqual(t, len(pdfPayload), careerdocx.MaxOutputBytes)
	require.Equal(t, pdfPayload, request(alice, pdfPath, 200))
	// Independently render the already captured approval, not a new preview query.
	expectedPDF := careerdocx.Document{}
	for _, blockID := range approved.AfterOrder {
		block := careerdocx.Block{}
		for _, claim := range groups[blockID].Members {
			block.Paragraphs = append(block.Paragraphs, claim.Value)
		}
		expectedPDF.Blocks = append(expectedPDF.Blocks, block)
	}
	rendered, err := careerpdf.Render(expectedPDF)
	require.NoError(t, err)
	require.Equal(t, rendered, pdfPayload)
	request(bob, pdfPath, 404)
	request(context.Background(), pdfPath, 401)
	request(types.WithExecutionTenant(alice, 12), pdfPath, 403)
	request(alice, "/api/v1/career/approved-versions/"+uuid.NewString()+"/export.pdf", 404)
	request(alice, pdfPath+"?", 422)
	request(bob, path, 404)
	request(context.Background(), path, 401)
	request(types.WithExecutionTenant(alice, 12), path, 403)
	request(alice, "/api/v1/career/approved-versions/"+uuid.NewString()+"/export.docx", 404)
	request(alice, path+"?format=docx", 422)
	// Synthetic fixture membership only. Preserve its original update timestamp
	// and restore even on assertion failure; never modify real user membership.
	func() {
		revoked := db.Exec("UPDATE tenant_members SET status='inactive' WHERE tenant_id=11 AND user_id='alice' AND status='active'")
		require.NoError(t, revoked.Error)
		require.EqualValues(t, 1, revoked.RowsAffected)
		defer func() {
			require.NoError(t, db.Exec("UPDATE tenant_members SET status='active' WHERE tenant_id=11 AND user_id='alice'").Error)
		}()
		request(alice, path, 403)
		request(alice, pdfPath, 403)
	}()
	require.Equal(t, payload, request(alice, path, 200))
	t.Cleanup(func() {
		// Enclosing match integration deletes the pinned JD before subtest cleanup.
		request(alice, path, 404)
		request(alice, pdfPath, 404)
	})
	t.Log("real PG approved historical version -> private HTTP DOCX -> exact ZIP/XML source text; revoked/deleted/cross-scope downloads deny attachment bytes")
}

// Decode actual DOCX rather than regex/substrings: restore Word line-break/tab
// elements to their original bytes and require the exact ordered paragraphs.
func approvedDOCXParagraphs(t *testing.T, payload []byte) []string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	require.NoError(t, err)
	require.Len(t, z.File, 5)
	allowed := map[string]bool{"[Content_Types].xml": true, "_rels/.rels": true, "word/document.xml": true, "word/_rels/document.xml.rels": true, "word/styles.xml": true}
	seen := map[string]bool{}
	paragraphs := []string{}
	const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	for _, part := range z.File {
		require.True(t, allowed[part.Name], part.Name)
		require.False(t, seen[part.Name], "duplicate ZIP entry")
		seen[part.Name] = true
		require.Equal(t, uint16(zip.Store), part.Method)
		input, e := part.Open()
		require.NoError(t, e)
		raw, e := io.ReadAll(io.LimitReader(input, int64(careerdocx.MaxOutputBytes)+1))
		require.NoError(t, e)
		require.NoError(t, input.Close())
		require.LessOrEqual(t, len(raw), careerdocx.MaxOutputBytes)
		decoder := xml.NewDecoder(bytes.NewReader(raw))
		var text strings.Builder
		insideText := false
		for {
			token, e := decoder.Token()
			if e == io.EOF {
				break
			}
			require.NoError(t, e)
			switch v := token.(type) {
			case xml.StartElement:
				for _, attr := range v.Attr {
					if attr.Name.Local == "TargetMode" {
						require.NotEqual(t, "External", attr.Value)
					}
				}
				require.NotContains(t, []string{"hyperlink", "instrText", "altChunk", "object", "OLEObject"}, v.Name.Local)
				if part.Name != "word/document.xml" || v.Name.Space != wordNS {
					continue
				}
				switch v.Name.Local {
				case "p":
					text.Reset()
				case "t":
					insideText = true
				case "tab":
					text.WriteByte('\t')
				case "br":
					text.WriteByte('\n')
				case "cr":
					t.Fatal("unexpected carriage return in exported approved source")
				}
			case xml.EndElement:
				if part.Name != "word/document.xml" || v.Name.Space != wordNS {
					continue
				}
				if v.Name.Local == "t" {
					insideText = false
				}
				if v.Name.Local == "p" {
					paragraphs = append(paragraphs, text.String())
				}
			case xml.CharData:
				if insideText {
					text.Write(v)
				}
			}
		}
	}
	require.Len(t, seen, 5)
	return paragraphs
}
