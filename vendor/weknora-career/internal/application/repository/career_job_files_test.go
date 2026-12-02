package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func jobFileCommand(media string) types.CareerSourceWrite {
	in := careerSourceCommand(types.CareerResume)
	in.Kind = types.CareerJob
	in.Title = "合成文件岗位"
	in.Company = "合成公司"
	in.Location = "合成城市"
	in.MediaType = media
	if media == "application/pdf" {
		in.FileName = "job.pdf"
	} else {
		in.FileName = "job.docx"
	}
	return in
}
func completeJobFixture(t *testing.T, f *structureFixture, ctx context.Context, doc *types.CareerDocumentMutation) (*types.CareerExtractionRun, *types.CareerStructureSource) {
	t.Helper()
	run, e := f.repo.Create(ctx, f.command(doc))
	require.NoError(t, e)
	lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.Equal(t, types.CareerJob, lease.Run.DocumentKind)
	out := extractionOutput()
	out.Markdown = "岗位要求 Go😀经验"
	locator := types.SourceLocator{Type: "pdf", Page: 3, Mapping: "exact"}
	if doc.Version.MediaType != "application/pdf" {
		locator = types.SourceLocator{Type: "docx", Block: 3, Mapping: "exact"}
	}
	out.SourceBlocks = []types.CareerExtractionBlock{{Start: 0, End: len([]rune(out.Markdown)), Locator: locator}}
	ok, e := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", out, f.now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	source, e := f.structures.Basis(ctx, types.CareerJob, doc.Document.ID, doc.Version.ID, &run.ID)
	require.NoError(t, e)
	return run, source
}
func TestCareerJobFilesPostgresOriginalExtractionAndSourcePins(t *testing.T) {
	for _, media := range []string{"application/pdf", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"} {
		t.Run(media, func(t *testing.T) {
			f := structurePG(t)
			ctx := careerRepoContext(11, "alice")
			command := jobFileCommand(media)
			doc, e := f.source.Write(ctx, command)
			require.NoError(t, e)
			replay, e := f.source.Write(ctx, command)
			require.NoError(t, e)
			require.True(t, replay.Replayed)
			require.Equal(t, "file", doc.Version.SourceKind)
			require.Equal(t, "not_started", doc.Version.ExtractionStatus)
			require.Nil(t, doc.Version.ExtractedText)
			version, bytes, e := f.source.DownloadForKind(ctx, types.CareerJob, doc.Document.ID, doc.Version.ID)
			require.NoError(t, e)
			require.Equal(t, command.Content, bytes)
			require.Equal(t, media, version.MediaType)
			_, _, e = f.source.Download(ctx, doc.Document.ID, doc.Version.ID)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			run, source := completeJobFixture(t, f, ctx, doc)
			require.Equal(t, "extracted_job", source.Basis.SourceProvenance)
			require.Equal(t, doc.Version.SHA256, source.Basis.SourceSHA256)
			require.NotEqual(t, source.Basis.SourceSHA256, source.Basis.TextSHA256)
			require.Equal(t, run.ID, *source.Basis.ExtractionRunID)
			if media == "application/pdf" {
				require.Equal(t, 3, source.Blocks[0].Locator.Page)
			} else {
				require.Equal(t, "docx", source.Blocks[0].Locator.Type)
				require.Equal(t, 3, source.Blocks[0].Locator.Block)
			}
			rows, n, e := f.repo.ListForKind(ctx, types.CareerJob, doc.Document.ID, doc.Version.ID, 20, 0)
			require.NoError(t, e)
			require.EqualValues(t, 1, n)
			require.Equal(t, types.CareerJob, rows[0].DocumentKind)
			_, _, e = f.repo.List(ctx, doc.Document.ID, doc.Version.ID, 20, 0)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			set, e := f.structures.Create(ctx, structureCommand(source))
			require.NoError(t, e)
			require.Equal(t, "extracted_job", set.Basis.SourceProvenance)
			policy, e := NewCareerNativePrivateRepository(f.db).CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: types.CareerJob, DocumentID: doc.Document.ID, VersionID: doc.Version.ID, ExtractionRunID: &run.ID, RequestKey: roadmapKey(), ExplicitConfirm: true})
			require.NoError(t, e)
			require.Equal(t, "active", policy.Status)
			require.NoError(t, f.source.Delete(ctx, types.CareerJob, doc.Document.ID, 1))
			_, e = f.structures.Get(ctx, set.ID, 0)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			_, e = f.repo.Get(ctx, run.ID)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			_, e = f.source.Write(ctx, command)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			var bindingCount int64
			require.NoError(t, f.db.Model(&types.CareerNativeSourceBinding{}).Where("policy_id=?", policy.ID).Count(&bindingCount).Error)
			require.Zero(t, bindingCount)
		})
	}
}
func TestCareerJobFilesPostgresManualFileVersionCompatibility(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	manual := f.job(t, ctx, "用户手写岗位要求")
	old, e := f.structures.Basis(ctx, types.CareerJob, manual.Document.ID, manual.Version.ID, nil)
	require.NoError(t, e)
	require.Equal(t, "provided_job_text", old.Basis.SourceProvenance)
	file := jobFileCommand("application/pdf")
	file.DocumentID = manual.Document.ID
	file.ExpectedRevision = 1
	uploaded, e := f.source.Write(ctx, file)
	require.NoError(t, e)
	run, parsed := completeJobFixture(t, f, ctx, uploaded)
	again, e := f.structures.Basis(ctx, types.CareerJob, manual.Document.ID, manual.Version.ID, nil)
	require.NoError(t, e)
	require.Equal(t, old.Basis, again.Basis)
	require.Equal(t, old.Text, again.Text)
	_, e = f.structures.Basis(ctx, types.CareerJob, uploaded.Document.ID, uploaded.Version.ID, nil)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.structures.Basis(ctx, types.CareerJob, manual.Document.ID, manual.Version.ID, &run.ID)
	require.ErrorIs(t, e, types.ErrCareerStructureInvalid)
	manualAgain := careerSourceCommand(types.CareerJob)
	manualAgain.DocumentID = manual.Document.ID
	manualAgain.ExpectedRevision = 2
	next, e := f.source.Write(ctx, manualAgain)
	require.NoError(t, e)
	latest, e := f.structures.Basis(ctx, types.CareerJob, next.Document.ID, next.Version.ID, nil)
	require.NoError(t, e)
	require.Equal(t, "provided_job_text", latest.Basis.SourceProvenance)
	historical, e := f.structures.Basis(ctx, types.CareerJob, uploaded.Document.ID, uploaded.Version.ID, &run.ID)
	require.NoError(t, e)
	require.Equal(t, parsed.Basis, historical.Basis)
	_, e = f.repo.Create(ctx, f.command(manual))
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, _, e = f.source.DownloadForKind(ctx, types.CareerJob, manual.Document.ID, manual.Version.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerJobFilesPostgresKindAdmissionAndLeaseFences(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	job, e := f.source.Write(ctx, jobFileCommand("application/pdf"))
	require.NoError(t, e)
	for _, kind := range []string{"", "other", types.CareerResume} {
		command := f.command(job)
		command.DocumentKind = kind
		_, e = f.repo.Create(ctx, command)
		require.Error(t, e)
	}
	command := f.command(job)
	run, e := f.repo.Create(ctx, command)
	require.NoError(t, e)
	wrong := command
	wrong.DocumentKind = types.CareerResume
	_, e = f.repo.Create(ctx, wrong)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = f.structures.Basis(ctx, types.CareerJob, job.Document.ID, job.Version.ID, &run.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = f.repo.Get(other, run.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, _, e = f.source.DownloadForKind(other, types.CareerJob, job.Document.ID, job.Version.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.Error(t, f.db.Model(&types.CareerExtractionRun{}).Where("id=?", run.ID).Update("document_kind", types.CareerResume).Error)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE tenant_id=11 AND user_id='alice'").Error)
	ok, e := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
	require.NoError(t, e)
	require.False(t, ok)
}
func TestCareerJobFilesPostgresOldOnlyMigrationRoundtrip(t *testing.T) {
	f := structurePG(t, true)
	ctx := careerRepoContext(11, "alice")
	resume := f.resume(t, ctx)
	basis := f.basis(t, ctx, resume)
	job := f.job(t, ctx, "保留手工JD")
	_, e := f.structures.Basis(ctx, types.CareerJob, job.Document.ID, job.Version.ID, nil)
	require.NoError(t, e)
	var before types.CareerExtractionReceipt
	require.NoError(t, f.db.Where("run_id=?", *basis.Basis.ExtractionRunID).Take(&before).Error)
	careerRepositoryMigration(t, f.db, "000154_career_job_files.down.sql")
	var old struct{ Kind *string }
	require.NoError(t, f.db.Raw("SELECT column_default AS kind FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='career_extraction_runs' AND column_name='document_kind'").Scan(&old).Error)
	// No new-binary CRUD is invoked while intentionally on legacy schema.
	careerRepositoryMigration(t, f.db, "000154_career_job_files.up.sql")
	got, e := f.repo.Get(ctx, *basis.Basis.ExtractionRunID)
	require.NoError(t, e)
	require.Equal(t, types.CareerResume, got.DocumentKind)
	var after types.CareerExtractionReceipt
	require.NoError(t, f.db.Where("request_key=?", before.RequestKey).Take(&after).Error)
	require.Equal(t, before, after)
	var column struct {
		Nullable string
		Default  *string
	}
	require.NoError(t, f.db.Raw("SELECT is_nullable AS nullable,column_default AS default FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='career_extraction_runs' AND column_name='document_kind'").Scan(&column).Error)
	require.Equal(t, "NO", column.Nullable)
	require.Nil(t, column.Default)
}
func TestCareerJobFilesPostgresRollbackRefusesLiveFileAndKeepsOpaqueReceipts(t *testing.T) {
	f := structurePG(t, true)
	ctx := careerRepoContext(11, "alice")
	command := jobFileCommand("application/pdf")
	doc, e := f.source.Write(ctx, command)
	require.NoError(t, e)
	run, _ := completeJobFixture(t, f, ctx, doc)
	down, e := os.ReadFile("../../../migrations/versioned/000154_career_job_files.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	_, e = f.repo.Get(ctx, run.ID)
	require.NoError(t, e)
	restoreCurrent1 := careerUpgradeTestSchema(t, f.db)
	require.NoError(t, f.source.Delete(ctx, types.CareerJob, doc.Document.ID, 1))
	restoreCurrent1() // Return to the deliberate historical migration schema.
	var before types.CareerDocumentReceipt
	require.NoError(t, f.db.Where("request_key=?", command.RequestKey).Take(&before).Error)
	require.True(t, before.Deleted)
	careerRepositoryMigration(t, f.db, "000154_career_job_files.down.sql")
	var after types.CareerDocumentReceipt
	require.NoError(t, f.db.Where("request_key=?", command.RequestKey).Take(&after).Error)
	require.Equal(t, before, after)
	careerRepositoryMigration(t, f.db, "000154_career_job_files.up.sql")
	_, e = f.source.Write(ctx, command)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerJobFilesPostgresSourceDeleteWinsCompletion(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	job, e := f.source.Write(ctx, jobFileCommand("application/pdf"))
	require.NoError(t, e)
	run, e := f.repo.Create(ctx, f.command(job))
	require.NoError(t, e)
	lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, e)
	db := structureParallel(t, f)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	require.NoError(t, NewCareerDocumentRepository(winner).Delete(ctx, types.CareerJob, job.Document.ID, 1))
	committed := true
	e = interviewCommitWhileWaiting(t, db, winner, context.Background(), func(wait context.Context) error {
		var e error
		committed, e = NewCareerExtractionRepository(db).Complete(wait, run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
		return e
	})
	require.NoError(t, e)
	require.False(t, committed)
}
func TestCareerJobFilesPostgresOutputDeletionDropsStructureAndPrivateBinding(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	job, e := f.source.Write(ctx, jobFileCommand("application/pdf"))
	require.NoError(t, e)
	run, source := completeJobFixture(t, f, ctx, job)
	set, e := f.structures.Create(ctx, structureCommand(source))
	require.NoError(t, e)
	p, e := NewCareerNativePrivateRepository(f.db).CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: types.CareerJob, DocumentID: job.Document.ID, VersionID: job.Version.ID, ExtractionRunID: &run.ID, ExplicitConfirm: true, RequestKey: roadmapKey()})
	require.NoError(t, e)
	require.NoError(t, f.db.Where("run_id=?", run.ID).Delete(&types.CareerExtractionOutput{}).Error)
	_, e = f.structures.Get(ctx, set.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerNativeSourceBinding{}).Where("policy_id=?", p.ID).Count(&n).Error)
	require.Zero(t, n)
	_, e = f.structures.Basis(ctx, types.CareerJob, job.Document.ID, job.Version.ID, &run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerJobFilesPostgresDifferentVersionRunRejected(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	first, e := f.source.Write(ctx, jobFileCommand("application/pdf"))
	require.NoError(t, e)
	run, _ := completeJobFixture(t, f, ctx, first)
	second, e := f.source.Write(ctx, jobFileCommand("application/pdf"))
	require.NoError(t, e)
	_, e = f.structures.Basis(ctx, types.CareerJob, second.Document.ID, second.Version.ID, &run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	bad := uuid.NewString()
	_, e = f.structures.Basis(ctx, types.CareerJob, first.Document.ID, first.Version.ID, &bad)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}

func TestCareerJobFilesPostgresDowngradeWaitsThenSeesCommittedFileJob(t *testing.T) {
	f := structurePG(t, true)
	ctx := careerRepoContext(11, "alice")
	db := structureParallel(t, f)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	// A live file-JD insert holds the source table locks before DOWN can take its
	// ACCESS EXCLUSIVE locks. The migration must check only after this insert commits.
	doc, e := NewCareerDocumentRepository(winner).Write(ctx, jobFileCommand("application/pdf"))
	require.NoError(t, e)
	down, e := os.ReadFile("../../../migrations/versioned/000154_career_job_files.down.sql")
	require.NoError(t, e)
	e = interviewCommitWhileWaiting(t, db, winner, context.Background(), func(wait context.Context) error {
		return db.WithContext(wait).Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error })
	})
	require.ErrorContains(t, e, "file job data requires current schema")
	var column int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='career_extraction_runs' AND column_name='document_kind'").Scan(&column).Error)
	require.EqualValues(t, 1, column)
	got, e := f.source.Get(ctx, types.CareerJob, doc.Document.ID)
	require.NoError(t, e)
	require.Equal(t, doc.Version.ID, got.Document.CurrentVersionID)
}
