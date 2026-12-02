package handler

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Minimal persisted identities; this fixture is not a login/auth middleware test.
func careerSeedHTTPAccess(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, sql := range []string{
		`CREATE TABLE tenants(id BIGINT PRIMARY KEY,status TEXT NOT NULL,deleted_at TIMESTAMP)`,
		`CREATE TABLE users(id TEXT PRIMARY KEY,is_active BOOLEAN NOT NULL,updated_at TIMESTAMP NOT NULL,deleted_at TIMESTAMP)`,
		`CREATE TABLE tenant_members(id BIGINT PRIMARY KEY,user_id TEXT NOT NULL,tenant_id BIGINT NOT NULL,status TEXT NOT NULL,updated_at TIMESTAMP NOT NULL,deleted_at TIMESTAMP)`,
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	for _, user := range []string{"alice", "bob"} {
		require.NoError(t, db.Exec(`INSERT INTO users(id,is_active,updated_at) VALUES(?,true,?)`, user, now).Error)
	}
	id := 0
	for _, tenant := range []uint64{1, 2, 11, 12} {
		require.NoError(t, db.Exec(`INSERT INTO tenants(id,status) VALUES(?,'active')`, tenant).Error)
		for _, user := range []string{"alice", "bob"} {
			id++
			require.NoError(t, db.Exec(`INSERT INTO tenant_members(id,user_id,tenant_id,status,updated_at) VALUES(?,?,?,'active',?)`, id, user, tenant, now).Error)
		}
	}
}
func TestCareerHTTPMembershipRevoked(t *testing.T) {
	r, db := careerHTTPFixture(t)
	ctx := careerHTTPContext(1, "alice")
	careerHTTPRequest(t, r, ctx, "PUT", "/profile", `{"display_name":"synthetic-private","expected_revision":0}`, 200)
	require.NoError(t, db.Exec(`DELETE FROM tenant_members WHERE user_id='alice' AND tenant_id=1`).Error)
	for _, path := range []string{"/profile", "/goals", "/dashboard"} {
		careerHTTPRequest(t, r, ctx, "GET", path, "", 403)
	}
	careerHTTPRequest(t, r, ctx, "PUT", "/profile", `{"display_name":"changed","expected_revision":1}`, 403)
	require.NoError(t, db.Exec(`DROP TABLE users`).Error)
	careerHTTPRequest(t, r, ctx, "GET", "/profile", "", 503)
}
func TestCareerDocumentsHTTPMembershipRevoked(t *testing.T) {
	r, db := careerDocumentsHTTP(t)
	ctx := careerHTTPContext(11, "alice")
	content := []byte("%PDF-1.7\nsynthetic membership fixture\n%%EOF")
	fields := [][2]string{{"title", "synthetic-private"}, {"idempotency_key", uuid.NewString()}}
	created := sourceResponse(t, sourceUpload(t, r, ctx, "/resumes", "source.pdf", content, fields, 201))
	id := created["document"].(map[string]any)["id"].(string)
	vid := created["version"].(map[string]any)["id"].(string)
	require.NoError(t, db.Exec(`UPDATE tenant_members SET status='suspended' WHERE user_id='alice' AND tenant_id=11`).Error)
	for _, path := range []string{"/resumes", "/jobs", "/resumes/" + id, "/resumes/" + uuid.NewString(), "/resumes/" + id + "/versions/" + vid + "/download"} {
		careerHTTPRequest(t, r, ctx, "GET", path, "", 403)
	}
	careerHTTPRequest(t, r, ctx, "DELETE", "/resumes/"+id+"?expected_revision=1", "", 403)
	sourceUpload(t, r, ctx, "/resumes", "source.pdf", content, fields, 403) // Replay cannot bypass revocation.
	require.NoError(t, db.Exec(`UPDATE tenant_members SET status='active' WHERE user_id='alice' AND tenant_id=11`).Error)
	careerHTTPRequest(t, r, ctx, "GET", "/resumes/"+id, "", 200)
	sourceUpload(t, r, ctx, "/resumes", "source.pdf", content, fields, 200)
	require.NoError(t, db.Exec(`DROP TABLE users`).Error)
	careerHTTPRequest(t, r, ctx, "GET", "/resumes/"+id, "", 503)
	careerHTTPRequest(t, r, ctx, "GET", "/resumes/"+uuid.NewString(), "", 503)
}
