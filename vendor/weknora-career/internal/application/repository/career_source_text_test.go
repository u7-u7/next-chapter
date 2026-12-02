package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func sourceTextFixture(t *testing.T, f *structureFixture, ctx context.Context, kind string) (*types.CareerDocumentMutation, *types.CareerExtractionRun, string) {
	t.Helper()
	command := careerSourceCommand(types.CareerResume)
	command.Kind = kind
	doc, e := f.source.Write(ctx, command)
	require.NoError(t, e)
	run, e := f.repo.Create(ctx, f.command(doc))
	require.NoError(t, e)
	lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, e)
	text := "\n 原始😀e\u0301文本\t<>&\n\n[链接](https://synthetic.invalid)\n"
	output := &types.CareerExtractionOutput{Markdown: text, SourceBlocks: []types.CareerExtractionBlock{}, Metadata: map[string]string{}}
	ok, e := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", output, f.now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	return doc, run, text
}
func TestCareerSourceTextPostgresExactHistoricalResumeAndJob(t *testing.T) {
	for _, kind := range []string{types.CareerResume, types.CareerJob} {
		t.Run(kind, func(t *testing.T) {
			f := structurePG(t)
			ctx := careerRepoContext(11, "alice")
			doc, run, text := sourceTextFixture(t, f, ctx, kind)
			repo := NewCareerSourceTextRepository(f.db)
			got, e := repo.Snapshot(ctx, run.ID)
			require.NoError(t, e)
			require.Equal(t, text, got.Text)
			require.Equal(t, structureDigest(text), got.TextSHA256)
			require.Equal(t, doc.Version.SHA256, got.SourceSHA256)
			require.NotEqual(t, got.SourceSHA256, got.TextSHA256)
			require.Equal(t, kind, got.DocumentKind)
			encoded, e := json.Marshal(got)
			require.NoError(t, e)
			require.JSONEq(t, "{}", string(encoded))
			// A later file version must not silently replace the original successful output.
			next := careerSourceCommand(types.CareerResume)
			next.Kind = kind
			next.DocumentID = doc.Document.ID
			next.ExpectedRevision = 1
			next.Content = []byte("later synthetic file bytes")
			next.SHA256 = structureDigest(string(next.Content))
			_, e = f.source.Write(ctx, next)
			require.NoError(t, e)
			old, e := repo.Snapshot(ctx, run.ID)
			require.NoError(t, e)
			require.Equal(t, got, old)
		})
	}
}
func TestCareerSourceTextPostgresScopeAndCurrentMembershipEpoch(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	_, run, _ := sourceTextFixture(t, f, ctx, types.CareerResume)
	repo := NewCareerSourceTextRepository(f.db)
	before, e := repo.Snapshot(ctx, run.ID)
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = repo.Snapshot(other, run.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	_, e = repo.Snapshot(types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{FullAccess: true}), run.ID)
	require.Error(t, e)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive',updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = repo.Snapshot(ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='active',updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	after, e := repo.Snapshot(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, before.Text, after.Text)
	require.NotEqual(t, before.MembershipUpdatedAt, after.MembershipUpdatedAt)
	require.Equal(t, before.MembershipID, after.MembershipID)
}
func TestCareerSourceTextPostgresNonSuccessReadNeverExpiresTask(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	doc := f.resume(t, ctx)
	command := f.command(doc)
	command.Now = f.now.Add(-time.Hour)
	run, e := f.repo.Create(ctx, command)
	require.NoError(t, e)
	var before types.CareerExtractionRun
	require.NoError(t, f.db.Take(&before, "id=?", run.ID).Error)
	_, e = NewCareerSourceTextRepository(f.db).Snapshot(ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	var after types.CareerExtractionRun
	require.NoError(t, f.db.Take(&after, "id=?", run.ID).Error)
	require.Equal(t, before, after)
	require.Equal(t, types.CareerExtractionQueued, after.Status)
}
func TestCareerSourceTextPostgresCancelledFailedAndMissingOutput(t *testing.T) {
	for _, state := range []string{types.CareerExtractionCancelled, types.CareerExtractionFailed, types.CareerExtractionSucceeded} {
		t.Run(state, func(t *testing.T) {
			f := structurePG(t)
			ctx := careerRepoContext(11, "alice")
			doc := f.resume(t, ctx)
			run, e := f.repo.Create(ctx, f.command(doc))
			require.NoError(t, e)
			if state == types.CareerExtractionCancelled {
				_, e = f.repo.Cancel(ctx, run.ID, f.now)
				require.NoError(t, e)
			} else {
				lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
				require.NoError(t, e)
				code := "parser_failure"
				var output *types.CareerExtractionOutput
				if state == types.CareerExtractionSucceeded {
					code = ""
					output = extractionOutput()
				}
				ok, e := f.repo.Complete(context.Background(), run.ID, lease.Token, state, code, output, f.now.Add(time.Second))
				require.NoError(t, e)
				require.True(t, ok)
				if state == types.CareerExtractionSucceeded {
					require.NoError(t, f.db.Where("run_id=?", run.ID).Delete(&types.CareerExtractionOutput{}).Error)
				}
			}
			_, e = NewCareerSourceTextRepository(f.db).Snapshot(ctx, run.ID)
			if state == types.CareerExtractionSucceeded {
				require.ErrorIs(t, e, types.ErrCareerNotFound)
			} else {
				require.ErrorIs(t, e, types.ErrCareerConflict)
			}
		})
	}
}
func TestCareerSourceTextPostgresInconsistentSourceSnapshotRejected(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	doc, run, _ := sourceTextFixture(t, f, ctx, types.CareerJob)
	var original types.CareerExtractionRun
	require.NoError(t, f.db.Take(&original, "id=?", run.ID).Error)
	// Explicit corrupt synthetic row fixture: no fake parser transport claim. DB
	// allows hash mismatch as an integrity check delegated to the source reader.
	corrupt := original
	corrupt.ID = uuid.NewString()
	corrupt.ParserVersion = "synthetic-wrong-hash/v1"
	corrupt.SourceSHA256 = structureDigest("not original bytes")
	require.NoError(t, f.db.Create(&corrupt).Error)
	_, e := NewCareerSourceTextRepository(f.db).Snapshot(ctx, corrupt.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	wrongKind := original
	wrongKind.ID = uuid.NewString()
	wrongKind.ParserVersion = "synthetic-wrong-kind/v1"
	wrongKind.DocumentKind = types.CareerResume
	require.Error(t, f.db.Create(&wrongKind).Error, "154 exact root kind FK rejects malformed identity before it can be read")
	other := f.job(t, ctx, "manual job is not extracted file")
	manual := original
	manual.ID = uuid.NewString()
	manual.DocumentID = other.Document.ID
	manual.VersionID = other.Version.ID
	manual.SourceSHA256 = other.Version.SHA256
	manual.ParserVersion = "synthetic-manual/v1"
	require.NoError(t, f.db.Create(&manual).Error)
	_, e = NewCareerSourceTextRepository(f.db).Snapshot(ctx, manual.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, f.source.Delete(ctx, types.CareerJob, doc.Document.ID, 1))
	_, e = NewCareerSourceTextRepository(f.db).Snapshot(ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerSourceTextPostgresDeletionFencedByOwnerLock(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	doc, run, _ := sourceTextFixture(t, f, ctx, types.CareerResume)
	db := structureParallel(t, f)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	require.NoError(t, NewCareerDocumentRepository(winner).Delete(ctx, types.CareerResume, doc.Document.ID, 1))
	e := interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerSourceTextRepository(db).Snapshot(wait, run.ID)
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
