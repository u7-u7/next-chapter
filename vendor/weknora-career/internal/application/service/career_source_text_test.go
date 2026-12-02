package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type sourceTextRepoDouble struct {
	calls int
	read  func(int) (*types.CareerSourceTextSnapshot, error)
}

func (r *sourceTextRepoDouble) Snapshot(_ context.Context, _ string) (*types.CareerSourceTextSnapshot, error) {
	r.calls++
	return r.read(r.calls)
}
func sourceTextFixture(ctx context.Context) *types.CareerSourceTextSnapshot {
	s, _ := types.CareerScopeFromContext(ctx)
	text := "\n 私有\t🙂é\n\n"
	return &types.CareerSourceTextSnapshot{TenantID: s.TenantID, SubjectID: s.SubjectID, DocumentKind: types.CareerResume, DocumentID: uuid.NewString(), VersionID: uuid.NewString(), RunID: uuid.NewString(), SourceSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("file"))), ParserVersion: "native/v1", Text: text, TextSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(text))), MembershipID: 1}
}
func TestCareerSourceTextExportReauthorizesAndNeverReturnsStaleBytes(t *testing.T) {
	for _, scenario := range []string{"ok", "deleted", "revoked", "text", "parser", "member", "scope", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			_, base, _ := compositionFixture()
			ctx, cancel := context.WithCancel(base)
			defer cancel()
			snap := sourceTextFixture(ctx)
			repo := &sourceTextRepoDouble{read: func(n int) (*types.CareerSourceTextSnapshot, error) {
				p := *snap
				if n == 2 {
					switch scenario {
					case "deleted":
						return nil, types.ErrCareerNotFound
					case "revoked":
						return nil, types.ErrCareerForbidden
					case "text":
						p.Text += "changed"
						p.TextSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(p.Text)))
					case "parser":
						p.ParserVersion = "new"
					case "member":
						p.MembershipID++
					case "scope":
						p.SubjectID = "other"
					}
				}
				return &p, nil
			}}
			svc := &careerSourceTextExportService{repo: repo, render: func(text string) ([]byte, error) {
				require.Equal(t, snap.Text, text)
				if scenario == "cancel" {
					cancel()
				}
				return []byte("test-renderer"), nil
			}}
			b, err := svc.DOCX(ctx, snap.RunID)
			if scenario == "ok" {
				require.NoError(t, err)
				require.NotEmpty(t, b)
				require.Equal(t, 2, repo.calls)
			} else {
				require.Error(t, err)
				require.Nil(t, b)
			}
		})
	}
}
func TestCareerSourceTextExportIdentityEarlyAndRedaction(t *testing.T) {
	_, ctx, _ := compositionFixture()
	p := sourceTextFixture(ctx)
	repo := &sourceTextRepoDouble{read: func(int) (*types.CareerSourceTextSnapshot, error) { return p, nil }}
	svc := NewCareerSourceTextExportService(repo)
	for _, bad := range []context.Context{context.Background(), context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))} {
		_, err := svc.DOCX(bad, p.RunID)
		require.Error(t, err)
	}
	_, err := svc.DOCX(ctx, "bad")
	require.Error(t, err)
	require.Zero(t, repo.calls)
	for _, format := range []string{"%s", "%v", "%+v", "%#v"} {
		require.NotContains(t, fmt.Sprintf(format, p), p.Text)
		require.Contains(t, fmt.Sprintf(format, p), "redacted")
	}
}
