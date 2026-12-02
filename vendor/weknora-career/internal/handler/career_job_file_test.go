package handler

import (
	"fmt"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestCareerJobFileHTTPOriginalVersionsAndCrossKindPrivacy(t *testing.T) {
	r, _ := careerDocumentsHTTP(t)
	alice := careerHTTPContext(11, "alice")
	bob := careerHTTPContext(11, "bob")
	key := uuid.NewString()
	content := []byte("%PDF-1.7 synthetic JD")
	fields := [][2]string{{"title", "JD PDF"}, {"company", "合成公司"}, {"location", "杭州"}, {"idempotency_key", key}}
	created := sourceResponse(t, sourceUpload(t, r, alice, "/jobs/files", "jd.pdf", content, fields, 201))
	doc := created["document"].(map[string]any)
	version := created["version"].(map[string]any)
	id := doc["id"].(string)
	vid := version["id"].(string)
	require.Equal(t, "job", doc["kind"])
	require.Equal(t, "file", version["source_kind"])
	require.Nil(t, version["extracted_text"])
	sourceUpload(t, r, alice, "/jobs/files", "jd.pdf", content, fields, 200)
	for _, tc := range []struct {
		path   string
		bob    bool
		status int
	}{{fmt.Sprintf("/jobs/%s/versions/%s/download", id, vid), false, 200}, {fmt.Sprintf("/resumes/%s/versions/%s/download", id, vid), false, 404}, {fmt.Sprintf("/jobs/%s/versions/%s/download", id, vid), true, 404}} {
		ctx := alice
		if tc.bob {
			ctx = bob
		}
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest("GET", tc.path, nil).WithContext(ctx))
		require.Equal(t, tc.status, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		if tc.status == 200 {
			require.Equal(t, content, out.Body.Bytes())
		}
	}
	bad := append(append([][2]string{}, fields...), [2]string{"source_kind", "manual"})
	sourceUpload(t, r, alice, "/jobs/files", "jd.pdf", content, bad, 400)
	bad = append(append([][2]string{}, fields...), [2]string{"company", "duplicate"})
	sourceUpload(t, r, alice, "/jobs/files", "jd.pdf", content, bad, 400)
	fields[3][1] = uuid.NewString()
	fields = append(fields, [2]string{"expected_revision", "1"})
	next := sourceResponse(t, sourceUpload(t, r, alice, "/jobs/"+id+"/file-versions", "jd2.pdf", content, fields, 201))
	require.EqualValues(t, 2, next["document"].(map[string]any)["revision"])
}
