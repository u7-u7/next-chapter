package repository

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func evaluationMemoryContent(v *types.CareerMemoryView) types.CareerEvaluationDatasetContent {
	c := evaluationManual()
	c.Evidence = []types.CareerEvaluationEvidenceInput{{ID: uuid.NewString(), SourceKind: "memory", MemoryRef: &types.CareerEvaluationMemoryRef{MemoryID: v.ID, Revision: v.Revision}}}
	c.Cases[0].AnnotationState = "human_confirmed"
	c.Cases[0].RelevantEvidenceIDs = []string{c.Evidence[0].ID}
	return c
}
func evaluationMemoryObservation(v *types.CareerEvaluationDatasetView) types.CareerEvaluationObservationCreate {
	return types.CareerEvaluationObservationCreate{RequestKey: roadmapKey(), Now: roadmapNow(), Content: types.CareerEvaluationObservationContent{DatasetRevision: v.Revision, K: 1, ProviderLabel: "人工观察，未运行检索", Cases: []types.CareerEvaluationCaseObservation{{CaseID: v.Cases[0].ID, State: "observed", Reason: "", RetrievedEvidenceIDs: []string{v.Evidence[0].ID}, Answer: "人工答案", Citations: []types.CareerEvaluationCitation{{AnswerStart: 0, AnswerEnd: 1, EvidenceID: v.Evidence[0].ID, Support: "unreviewed"}}}}}}
}
func evaluationConfirmedMemory(t *testing.T, r interfaces.CareerMemoryRepository, ctx context.Context, create types.CareerMemoryCreate) *types.CareerMemoryView {
	t.Helper()
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	v, e = r.Confirm(ctx, v.ID, memoryConfirm(v.Revision))
	require.NoError(t, e)
	require.Nil(t, v.UsagePolicy, "catalog confirmation is separate from any personalization/send grant")
	return v
}

func TestCareerEvaluationMemoryPostgresCanonicalHistoryAndReceipt(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	r := NewCareerEvaluationRepository(f.db)
	m := evaluationConfirmedMemory(t, memories, ctx, memoryCreate())
	content := evaluationMemoryContent(m)
	create := evaluationCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.False(t, v.SourceState.Changed)
	require.Equal(t, m.Content, v.Evidence[0].Quote)
	require.Equal(t, structureDigest(m.Content), v.Evidence[0].MemoryBasis.ContentSHA256)
	require.Empty(t, v.Evidence[0].Basis)
	raw, e := json.Marshal(v.Evidence[0])
	require.NoError(t, e)
	for _, field := range []string{"document_id", "document_kind", "version_id", "extraction_run_id", "\"start\"", "\"end\"", "\"basis\"", "usage_policy", "tenant_id"} {
		require.NotContains(t, string(raw), field)
	}
	imported := evaluationMemoryObservation(v)
	obs, e := r.ImportObservation(ctx, v.ID, imported)
	require.NoError(t, e)
	require.Equal(t, "manual_observation", obs.Origin)
	require.Equal(t, "user_reported_unverified", obs.ProviderVerification)
	require.EqualValues(t, 1, obs.Report.Cases[0].HitCount)
	list, n, e := r.List(ctx, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, n)
	require.Equal(t, 1, list[0].EvidenceCount)
	pending, e := memories.Edit(ctx, m.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: m.Kind, Content: "新版本仍待确认"}, ExpectedRevision: m.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	old, e := r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.True(t, old.SourceState.Changed)
	require.Equal(t, v.CareerEvaluationDatasetSnapshot, old.CareerEvaluationDatasetSnapshot)
	again, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, old, again)
	_, e = r.Create(ctx, evaluationCreate(content))
	require.ErrorIs(t, e, types.ErrCareerConflict, "old confirmed revision cannot become a fresh source")
	_, e = r.Create(ctx, evaluationCreate(evaluationMemoryContent(pending)))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	for _, field := range []string{"end", "document"} {
		dirty := create
		dirty.Content.Evidence = append([]types.CareerEvaluationEvidenceInput{}, content.Evidence...)
		if field == "end" {
			dirty.Content.Evidence[0].End = 1
		} else {
			dirty.Content.Evidence[0].DocumentID = uuid.NewString()
		}
		_, e = r.Create(ctx, dirty)
		require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid, "forbidden fields must be rejected before same-key replay")
	}
	edit := types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()}
	edit.Content.Title = "历史标注仍可编辑"
	next, e := r.Edit(ctx, v.ID, edit)
	require.NoError(t, e)
	require.True(t, next.SourceState.Changed)
	dirty := edit
	dirty.Content.Evidence = append([]types.CareerEvaluationEvidenceInput{}, content.Evidence...)
	dirty.Content.Evidence[0].Start = 1
	_, e = r.Edit(ctx, v.ID, dirty)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	imported.RequestKey = roadmapKey()
	historical, e := r.ImportObservation(ctx, v.ID, imported)
	require.NoError(t, e)
	require.True(t, historical.SourceState.Changed)
	require.Equal(t, obs.Report, historical.Report)
	_, n, e = r.Revisions(ctx, v.ID, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, n)
	require.Zero(t, recallCount(t, f.db, "career_model_request_reservations", "tenant_id=11 AND subject_id='web_user:alice'"))
}

func TestCareerEvaluationMemoryPostgresScopeDuplicatesAndSourceChanges(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	r := NewCareerEvaluationRepository(f.db)
	m := evaluationConfirmedMemory(t, memories, ctx, memoryCreate())
	c := evaluationMemoryContent(m)
	duplicate := c.Evidence[0]
	duplicate.ID = uuid.NewString()
	c.Evidence = append(c.Evidence, duplicate)
	_, e := r.Create(ctx, evaluationCreate(c))
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Create(other, evaluationCreate(evaluationMemoryContent(m)))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	sources, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
	linked := evaluationConfirmedMemory(t, memories, ctx, create)
	v, e := r.Create(ctx, evaluationCreate(evaluationMemoryContent(linked)))
	require.NoError(t, e)
	_, e = f.matches.Review(ctx, report.ID, 1, matchSupported(t, sources))
	require.NoError(t, e)
	old, e := r.Get(ctx, v.ID, 0)
	require.NoError(t, e)
	require.True(t, old.SourceState.Changed)
	require.Equal(t, linked.Content, old.Evidence[0].Quote)
	_, e = r.Create(ctx, evaluationCreate(evaluationMemoryContent(linked)))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = r.Get(ctx, v.ID, 0)
	require.Error(t, e)
}

func TestCareerEvaluationMemoryPostgresHistoricalUnionDeletionImpact(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	r := NewCareerEvaluationRepository(f.db)
	m := evaluationConfirmedMemory(t, memories, ctx, memoryCreate())
	content := evaluationMemoryContent(m)
	content.Evidence = append(content.Evidence, evaluationContent(t, f.structureFixture, ctx).Evidence...)
	create := evaluationCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	deletions := NewCareerDeletionImpactRepository(f.db)
	preview := func() *types.CareerDeletionImpactPreview {
		p, e := deletions.Preview(ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "memory", ID: m.ID, ExpectedRevision: m.Revision, Operation: "delete"}})
		require.NoError(t, e)
		return p
	}
	apply := func(p *types.CareerDeletionImpactPreview) error {
		_, e := deletions.Apply(ctx, types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
		return e
	}
	initial := preview()
	imported := evaluationMemoryObservation(v)
	obs, e := r.ImportObservation(ctx, v.ID, imported)
	require.NoError(t, e)
	require.ErrorIs(t, apply(initial), types.ErrCareerDeletionPreviewStale)
	beforeEdit := preview()
	reduced := evaluationManual()
	edit := types.CareerEvaluationDatasetEdit{Content: reduced, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()}
	_, e = r.Edit(ctx, v.ID, edit)
	require.NoError(t, e)
	require.ErrorIs(t, apply(beforeEdit), types.ErrCareerDeletionPreviewStale)
	fresh := preview()
	seen := map[string]bool{}
	for _, item := range fresh.Items {
		seen[item.Kind+":"+item.ID] = true
		require.False(t, item.DeliveryMayHaveOccurred)
	}
	require.True(t, seen["evaluation:"+v.ID], "latest removal does not erase historical source dependency")
	require.True(t, seen["evaluation_observation:"+obs.ID])
	require.NoError(t, apply(fresh))
	evaluationAbsentTest(t, f.db, v.ID)
	memoryAssertAbsent(t, f.db, m.ID)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Edit(ctx, v.ID, edit)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.ImportObservation(ctx, v.ID, imported)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	for _, key := range []string{create.RequestKey, edit.RequestKey, imported.RequestKey} {
		var receipt types.CareerEvaluationReceipt
		require.NoError(t, f.db.Take(&receipt, "request_key=?", key).Error)
		require.Nil(t, receipt.DatasetID)
		require.Nil(t, receipt.Revision)
		require.Nil(t, receipt.ObservationID)
		require.Empty(t, receipt.Fingerprint)
	}
}

func TestCareerEvaluationMemoryPostgresConvergingUpstreamCascade(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	r := NewCareerEvaluationRepository(f.db)
	_, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: 1, RequirementID: report.Assessments[0].RequirementID}}
	a := evaluationConfirmedMemory(t, memories, ctx, create)
	create.RequestKey = roadmapKey()
	b := evaluationConfirmedMemory(t, memories, ctx, create)
	content := evaluationMemoryContent(a)
	content.Evidence = append(content.Evidence, evaluationMemoryContent(b).Evidence[0], types.CareerEvaluationEvidenceInput{ID: uuid.NewString(), DocumentKind: "resume", DocumentID: report.Basis.Resume.Source.DocumentID, VersionID: report.Basis.Resume.Source.VersionID, ExtractionRunID: report.Basis.Resume.Source.ExtractionRunID, Start: 0, End: 2})
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	obs, e := r.ImportObservation(ctx, v.ID, evaluationMemoryObservation(v))
	require.NoError(t, e)
	preview, e := NewCareerDeletionImpactRepository(f.db).Preview(ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "resume", ID: report.Basis.Resume.Source.DocumentID, ExpectedRevision: 1, Operation: "delete"}})
	require.NoError(t, e)
	count := 0
	for _, item := range preview.Items {
		if item.Kind == "evaluation" && item.ID == v.ID {
			count++
		}
	}
	require.Equal(t, 1, count, "direct and two indirect paths must converge without duplicate roots")
	_, e = NewCareerDeletionImpactRepository(f.db).Apply(ctx, types.CareerDeletionApply{PreviewID: preview.ID, ExpectedDigest: preview.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
	require.NoError(t, e)
	evaluationAbsentTest(t, f.db, v.ID)
	memoryAssertAbsent(t, f.db, a.ID)
	memoryAssertAbsent(t, f.db, b.ID)
	_, e = r.GetObservation(ctx, v.ID, obs.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}

func TestCareerEvaluationMemoryPostgresActualOwnerLockAndSafeDown(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	r := NewCareerEvaluationRepository(f.db)
	careerRepositoryMigration(t, f.db, "000171_career_evaluation_memory.down.sql")
	careerRepositoryMigration(t, f.db, "000171_career_evaluation_memory.up.sql")
	m := evaluationConfirmedMemory(t, memories, ctx, memoryCreate())
	content := evaluationMemoryContent(m)
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: evaluationManual(), ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	down, e := os.ReadFile("../../../migrations/versioned/000171_career_evaluation_memory.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }), "historical memory evidence blocks downgrade even after latest removal")
	db := structureParallel(t, f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	_, e = NewCareerMemoryRepository(winner).Edit(ctx, m.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: m.Kind, Content: "并发编辑后的待确认正文"}, ExpectedRevision: m.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerEvaluationRepository(db).Create(wait, evaluationCreate(content))
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	old, e := r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.True(t, old.SourceState.Changed)
}

func TestCareerEvaluationMemoryPostgresCanonicalInsertBackstops(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	r := NewCareerEvaluationRepository(f.db)
	m := evaluationConfirmedMemory(t, memories, ctx, memoryCreate())
	v, e := r.Create(ctx, evaluationCreate(evaluationMemoryContent(m)))
	require.NoError(t, e)
	var original types.CareerEvaluationEvidenceRecord
	require.NoError(t, f.db.Take(&original, "dataset_id=?", v.ID).Error)
	for _, change := range []string{"forged_hash", "foreign_owner", "mixed_document", "missing_hash"} {
		bad := original
		bad.EvidenceID = uuid.NewString()
		bad.Input.ID = bad.EvidenceID
		basis := *original.MemoryBasis
		bad.MemoryBasis = &basis
		switch change {
		case "forged_hash":
			bad.MemoryBasis.ContentSHA256 = structureDigest("forged")
		case "foreign_owner":
			bad.SubjectID = "web_user:bob"
		case "mixed_document":
			id := uuid.NewString()
			bad.DocumentID = &id
		case "missing_hash":
			bad.MemoryBasis.ContentSHA256 = ""
		}
		require.Error(t, f.db.Create(&bad).Error, change)
	}
	_, e = memories.Edit(ctx, m.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: m.Kind, Content: "新待确认版本"}, ExpectedRevision: m.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	stale := original
	stale.EvidenceID = uuid.NewString()
	stale.Input.ID = stale.EvidenceID
	require.Error(t, f.db.Create(&stale).Error, "DB insert cannot fresh-bind an old confirmed revision")
	require.EqualValues(t, 1, recallCount(t, f.db, "career_evaluation_evidence", "dataset_id=?", v.ID))
}

func TestCareerEvaluationLegacyFingerprintShape(t *testing.T) {
	content := evaluationManual()
	input := types.CareerEvaluationEvidenceInput{ID: uuid.NewString(), DocumentKind: "job", DocumentID: uuid.NewString(), VersionID: uuid.NewString(), Start: 0, End: 1}
	content.Evidence = []types.CareerEvaluationEvidenceInput{input}
	command := evaluationCreate(content)
	command.Now = time.Time{}
	oldInput := struct {
		ID              string  `json:"id"`
		DocumentKind    string  `json:"document_kind"`
		DocumentID      string  `json:"document_id"`
		VersionID       string  `json:"version_id"`
		ExtractionRunID *string `json:"extraction_run_id,omitempty"`
		Start           int     `json:"start"`
		End             int     `json:"end"`
	}{input.ID, input.DocumentKind, input.DocumentID, input.VersionID, input.ExtractionRunID, input.Start, input.End}
	oldContent := struct {
		Title    string                       `json:"title"`
		Evidence any                          `json:"evidence"`
		Cases    []types.CareerEvaluationCase `json:"cases"`
	}{content.Title, []any{oldInput}, content.Cases}
	oldCommand := struct {
		Content    any
		RequestKey string
		Now        time.Time
	}{oldContent, command.RequestKey, time.Time{}}
	old, e := evaluationFingerprint("create", "", "", oldCommand)
	require.NoError(t, e)
	current, e := evaluationFingerprint("create", "", "", command)
	require.NoError(t, e)
	require.Equal(t, old, current, "omitted source_kind must preserve pre171 scoped receipt fingerprints")
}

func evaluationPG(t *testing.T, legacy ...bool) (*structureFixture, interfaces.CareerEvaluationRepository, context.Context) {
	t.Helper()
	f := structurePG(t, legacy...)
	if careerLegacyFixture(legacy) {
		b, e := os.ReadFile("../../../migrations/versioned/000153_career_evaluation.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(b)).Error)
	}
	return f, NewCareerEvaluationRepository(f.db), careerRepoContext(11, "alice")
}
func evaluationContent(t *testing.T, f *structureFixture, ctx context.Context) types.CareerEvaluationDatasetContent {
	t.Helper()
	doc := f.job(t, ctx, "甲乙😀丁")
	items := []types.CareerEvaluationEvidenceInput{}
	for i := 0; i < 4; i++ {
		items = append(items, types.CareerEvaluationEvidenceInput{ID: uuid.NewString(), DocumentKind: "job", DocumentID: doc.Document.ID, VersionID: doc.Version.ID, Start: i, End: i + 1})
	}
	return types.CareerEvaluationDatasetContent{Title: "人工标注的合成目录", Evidence: items, Cases: []types.CareerEvaluationCase{{ID: uuid.NewString(), Question: "合成问题", AnnotationState: "human_confirmed", RelevantEvidenceIDs: []string{items[0].ID, items[2].ID}, ReferenceAnswer: "人工参考不是客观真相"}}}
}
func evaluationCreate(c types.CareerEvaluationDatasetContent) types.CareerEvaluationDatasetCreate {
	return types.CareerEvaluationDatasetCreate{Content: c, RequestKey: roadmapKey(), Now: roadmapNow()}
}
func evaluationManual() types.CareerEvaluationDatasetContent {
	return types.CareerEvaluationDatasetContent{Title: "纯手工待标注", Evidence: []types.CareerEvaluationEvidenceInput{}, Cases: []types.CareerEvaluationCase{{ID: uuid.NewString(), Question: "等待人工观察", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}, ReferenceAnswer: ""}}}
}
func evaluationImport(v *types.CareerEvaluationDatasetView) types.CareerEvaluationObservationCreate {
	latency := int64(123)
	return types.CareerEvaluationObservationCreate{RequestKey: roadmapKey(), Now: roadmapNow(), Content: types.CareerEvaluationObservationContent{DatasetRevision: v.Revision, K: 3, ProviderLabel: "用户自报标签，并非原生运行", Cases: []types.CareerEvaluationCaseObservation{{CaseID: v.Cases[0].ID, State: "observed", Reason: "", RetrievedEvidenceIDs: []string{v.Evidence[1].ID, v.Evidence[0].ID, v.Evidence[3].ID}, Answer: "甲😀答", Citations: []types.CareerEvaluationCitation{{AnswerStart: 1, AnswerEnd: 2, EvidenceID: v.Evidence[2].ID, Support: "unsupported"}}, ReportedLatencyMS: &latency}}}}
}
func evaluationAbsentTest(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	for _, x := range []struct {
		model any
		col   string
	}{{&types.CareerEvaluationRecord{}, "id"}, {&types.CareerEvaluationSnapshotRecord{}, "dataset_id"}, {&types.CareerEvaluationEvidenceRecord{}, "dataset_id"}, {&types.CareerEvaluationObservationRecord{}, "dataset_id"}} {
		var n int64
		require.NoError(t, db.Model(x.model).Where(x.col+"=?", id).Count(&n).Error)
		require.Zero(t, n)
	}
}
func TestCareerEvaluationPostgresReportHistoryAndReplay(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	create := evaluationCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, "😀", v.Evidence[2].Quote)
	command := evaluationImport(v)
	observation, e := r.ImportObservation(ctx, v.ID, command)
	require.NoError(t, e)
	require.Equal(t, "manual_observation", observation.Origin)
	require.Equal(t, "user_reported_unverified", observation.ProviderVerification)
	metric := observation.Report.Cases[0]
	require.EqualValues(t, 1, metric.PrecisionAtK.Numerator)
	require.EqualValues(t, 3, metric.PrecisionAtK.Denominator)
	require.EqualValues(t, 2, metric.RecallAtK.Denominator)
	require.EqualValues(t, 2, metric.ReciprocalRankAtK.Denominator)
	require.Equal(t, 1, metric.Citations.Unsupported)
	again, e := r.ImportObservation(ctx, v.ID, command)
	require.NoError(t, e)
	require.Equal(t, observation.CareerEvaluationObservation, again.CareerEvaluationObservation)
	content.Title = "新版本不改旧报告"
	content.Cases = append([]types.CareerEvaluationCase{}, content.Cases...)
	content.Cases[0].RelevantEvidenceIDs = []string{content.Evidence[1].ID}
	edited, e := r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	require.EqualValues(t, 2, edited.Revision)
	old, e := r.GetObservation(ctx, v.ID, observation.ID)
	require.NoError(t, e)
	require.Equal(t, observation.Report, old.Report)
	recovered, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.EqualValues(t, 1, recovered.Revision)
	// Old pinned revision remains importable, never rebound to current gold.
	command.RequestKey = roadmapKey()
	oldImport, e := r.ImportObservation(ctx, v.ID, command)
	require.NoError(t, e)
	require.Equal(t, observation.Report, oldImport.Report)
	list, n, e := r.ListObservations(ctx, v.ID, 100, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, n)
	require.Len(t, list, 2)
	revisions, n, e := r.Revisions(ctx, v.ID, 100, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, n)
	require.Len(t, revisions, 2)
}
func TestCareerEvaluationPostgresEvidenceIdentityAndUnionCascade(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	create := evaluationCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	observation, e := r.ImportObservation(ctx, v.ID, evaluationImport(v))
	require.NoError(t, e)
	changed := content
	changed.Evidence = append([]types.CareerEvaluationEvidenceInput{}, content.Evidence...)
	changed.Evidence[0].Start = 1
	changed.Evidence[0].End = 2
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: changed, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	reduced := evaluationManual()
	reduced.Cases[0].ID = content.Cases[0].ID
	next, e := r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: reduced, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: next.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	// A retired span may be selected under a NEW ID; old dependencies remain.
	reused := content
	reused.Evidence = append([]types.CareerEvaluationEvidenceInput{}, content.Evidence...)
	for i := range reused.Evidence {
		reused.Evidence[i].ID = uuid.NewString()
	}
	reused.Cases = []types.CareerEvaluationCase{{ID: content.Cases[0].ID, Question: "重新选择旧段", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}}}
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: reused, ExpectedRevision: 2, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	manual, e := r.Create(ctx, evaluationCreate(evaluationManual()))
	require.NoError(t, e)
	require.NoError(t, f.source.Delete(ctx, "job", content.Evidence[0].DocumentID, 1))
	evaluationAbsentTest(t, f.db, v.ID)
	_, e = r.GetObservation(ctx, v.ID, observation.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Get(ctx, manual.ID, 0)
	require.NoError(t, e)
}
func TestCareerEvaluationPostgresDuplicateAndForeignEvidence(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	duplicate := content.Evidence[0]
	duplicate.ID = uuid.NewString()
	content.Evidence = append(content.Evidence, duplicate)
	_, e := r.Create(ctx, evaluationCreate(content))
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	content = evaluationContent(t, f, careerRepoContext(11, "bob"))
	_, e = r.Create(ctx, evaluationCreate(content))
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	manual, e := r.Create(ctx, evaluationCreate(evaluationManual()))
	require.NoError(t, e)
	_, e = r.Edit(ctx, manual.ID, types.CareerEvaluationDatasetEdit{Content: evaluationContent(t, f, ctx), ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerEvaluationPostgresObservationDeleteReceiptAndDatasetDelete(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	create := evaluationCreate(evaluationContent(t, f, ctx))
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	imported := evaluationImport(v)
	obs, e := r.ImportObservation(ctx, v.ID, imported)
	require.NoError(t, e)
	del := types.CareerEvaluationObservationDelete{RequestKey: roadmapKey()}
	require.NoError(t, r.DeleteObservation(ctx, v.ID, obs.ID, del))
	require.NoError(t, r.DeleteObservation(ctx, v.ID, obs.ID, del))
	_, e = r.ImportObservation(ctx, v.ID, imported)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.ErrorIs(t, r.DeleteObservation(ctx, uuid.NewString(), obs.ID, del), types.ErrCareerConflict)
	deleteDataset := types.CareerEvaluationDatasetDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}
	require.NoError(t, r.Delete(ctx, v.ID, deleteDataset))
	require.NoError(t, r.Delete(ctx, v.ID, deleteDataset))
	evaluationAbsentTest(t, f.db, v.ID)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerEvaluationPostgresScopeMemberAndInvalidObservation(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	v, e := r.Create(ctx, evaluationCreate(evaluationContent(t, f, ctx)))
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, v.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.ImportObservation(other, v.ID, evaluationImport(v))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	_, e = r.Get(types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{FullAccess: true}), v.ID, 0)
	require.Error(t, e)
	invalid := evaluationImport(v)
	invalid.Content.Cases = []types.CareerEvaluationCaseObservation{}
	_, e = r.ImportObservation(ctx, v.ID, invalid)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	invalid = evaluationImport(v)
	invalid.Content.Cases[0].RetrievedEvidenceIDs[0] = uuid.NewString()
	_, e = r.ImportObservation(ctx, v.ID, invalid)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	invalid = evaluationImport(v)
	invalid.Content.Cases[0].RetrievedEvidenceIDs[1] = invalid.Content.Cases[0].RetrievedEvidenceIDs[0]
	_, e = r.ImportObservation(ctx, v.ID, invalid)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = r.Get(ctx, v.ID, 0)
	require.Error(t, e)
}
func TestCareerEvaluationPostgresConcurrentEditUsesRealLockWait(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	create := evaluationCreate(evaluationManual())
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	db := structureParallel(t, f)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	edit := types.CareerEvaluationDatasetEdit{Content: create.Content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()}
	_, e = NewCareerEvaluationRepository(winner).Edit(ctx, v.ID, edit)
	require.NoError(t, e)
	edit.RequestKey = roadmapKey()
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerEvaluationRepository(db).Edit(wait, v.ID, edit)
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerEvaluationPostgresSourceDeleteWinsImportLock(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	db := structureParallel(t, f)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	// Source deletion is a genuine owner-scoped repository operation on this transaction.
	require.NoError(t, NewCareerDocumentRepository(winner).Delete(ctx, "job", content.Evidence[0].DocumentID, 1))
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerEvaluationRepository(db).ImportObservation(wait, v.ID, evaluationImport(v))
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	evaluationAbsentTest(t, f.db, v.ID)
}
func TestCareerEvaluationPostgresCapacityRecoveryAndDeletion(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	create := evaluationCreate(evaluationManual())
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	for i := 1; i < types.CareerEvaluationMaxDatasets; i++ {
		_, e = r.Create(ctx, evaluationCreate(evaluationManual()))
		require.NoError(t, e)
	}
	_, e = r.Create(ctx, evaluationCreate(evaluationManual()))
	require.ErrorIs(t, e, types.ErrCareerEvaluationLimit)
	_, e = r.Create(ctx, create)
	require.NoError(t, e)
	// Opaque quota fixture, not a claim of completed user operations.
	require.NoError(t, f.db.Exec(`INSERT INTO career_evaluation_receipts(tenant_id,subject_id,request_key,operation,fingerprint,deleted) SELECT 11,'web_user:alice',md5('eval-'||g::text)||md5('eval2-'||g::text),'create','',false FROM generate_series(1,9980)g`).Error)
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: create.Content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerEvaluationLimit)
	_, e = r.Create(ctx, create)
	require.NoError(t, e)
	require.NoError(t, r.Delete(ctx, v.ID, types.CareerEvaluationDatasetDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}))
	evaluationAbsentTest(t, f.db, v.ID)
}
func TestCareerEvaluationPostgresImmutableAndSafeDown(t *testing.T) {
	f, r, ctx := evaluationPG(t, true)
	down, e := os.ReadFile("../../../migrations/versioned/000153_career_evaluation.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	up, e := os.ReadFile("../../../migrations/versioned/000153_career_evaluation.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(up)).Error)
	// Persist a genuine pre171 document catalog/receipt using only its columns.
	create := evaluationCreate(evaluationContent(t, f, ctx))
	legacy := NewCareerEvaluationRepository(f.db.Omit("MemoryID", "MemoryRevision", "MemoryBasis"))
	before, e := legacy.Create(ctx, create)
	require.NoError(t, e)
	beforeJSON, e := json.Marshal(before)
	require.NoError(t, e)
	var oldReceipt types.CareerEvaluationReceipt
	require.NoError(t, f.db.Take(&oldReceipt, "request_key=?", create.RequestKey).Error)
	// Keep153's historical empty down/up assertion above; current repository
	// operations below require the complete supported schema, including171.
	careerUpgradeTestSchema(t, f.db)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	afterJSON, e := json.Marshal(v)
	require.NoError(t, e)
	require.Equal(t, beforeJSON, afterJSON)
	var newReceipt types.CareerEvaluationReceipt
	require.NoError(t, f.db.Take(&newReceipt, "request_key=?", create.RequestKey).Error)
	require.Equal(t, oldReceipt, newReceipt, "171 must not rewrite old JSON, hashes or receipt identity")
	o, e := r.ImportObservation(ctx, v.ID, evaluationImport(v))
	require.NoError(t, e)
	require.Error(t, f.db.Exec("UPDATE career_evaluation_snapshots SET byte_size=1 WHERE dataset_id=?", v.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_evaluation_observations SET byte_size=1 WHERE id=?", o.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_evaluation_evidence SET byte_size=1 WHERE dataset_id=?", v.ID).Error)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.NoError(t, r.Delete(ctx, v.ID, types.CareerEvaluationDatasetDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}))
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
}

func TestCareerEvaluationMemoryPostgresExplicitDocumentRollbackGuard(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	content.Evidence[0].SourceKind = "document"
	_, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	down, e := os.ReadFile("../../../migrations/versioned/000171_career_evaluation_memory.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }), "old strict clients cannot recover a receipt with an explicit source_kind fingerprint")
}

func TestCareerEvaluationPostgresDifferentRunsSameTextCannotDuplicateUnits(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	resume := f.resume(t, ctx)
	a := f.basis(t, ctx, resume)
	// A second real synthetic extraction receipt/output, different parser version,
	// deliberately returns identical text. No parser transport or model is called.
	command := f.command(resume)
	command.ParserVersion = "synthetic-parser/v2"
	run, e := f.repo.Create(ctx, command)
	require.NoError(t, e)
	lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, e)
	ok, e := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	content := evaluationManual()
	first := types.CareerEvaluationEvidenceInput{ID: uuid.NewString(), DocumentKind: "resume", DocumentID: resume.Document.ID, VersionID: resume.Version.ID, ExtractionRunID: a.Basis.ExtractionRunID, Start: 0, End: 2}
	second := first
	second.ID = uuid.NewString()
	second.ExtractionRunID = &run.ID
	content.Evidence = []types.CareerEvaluationEvidenceInput{first, second}
	_, e = r.Create(ctx, evaluationCreate(content))
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	content.Evidence = []types.CareerEvaluationEvidenceInput{first}
	create := evaluationCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, "证据", v.Evidence[0].Quote)
	// Retire first ID then choose the same span through the other run under a NEW ID.
	empty := content
	empty.Evidence = []types.CareerEvaluationEvidenceInput{}
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: empty, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	content.Evidence = []types.CareerEvaluationEvidenceInput{second}
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: 2, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerEvaluationEvidenceRecord{}).Where("dataset_id=?", v.ID).Count(&count).Error)
	require.EqualValues(t, 2, count)
	// Direct synthetic output deletion tests the FK lifecycle even though it is not a public endpoint.
	require.NoError(t, f.db.Where("run_id=?", *a.Basis.ExtractionRunID).Delete(&types.CareerExtractionOutput{}).Error)
	evaluationAbsentTest(t, f.db, v.ID)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerEvaluationPostgresPinnedSourceChangedDoesNotRewriteEvidence(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	create := evaluationCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.False(t, v.SourceState.Changed)
	update := careerSourceCommand(types.CareerJob)
	update.DocumentID = content.Evidence[0].DocumentID
	update.ExpectedRevision = 1
	update.Content = []byte("完全不同的岗位描述")
	update.SHA256 = structureDigest(string(update.Content))
	_, e = f.source.Write(ctx, update)
	require.NoError(t, e)
	pinned, e := r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.True(t, pinned.SourceState.Changed)
	require.Equal(t, v.CareerEvaluationDatasetSnapshot, pinned.CareerEvaluationDatasetSnapshot)
	replay, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.True(t, replay.SourceState.Changed)
	require.Equal(t, v.Evidence, replay.Evidence)
}

func TestCareerEvaluationPostgresSourceMemoIsOperationLocalAndChecksEachPin(t *testing.T) {
	f, r, ctx := evaluationPG(t)
	content := evaluationContent(t, f, ctx)
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	versionReads := 0
	callback := "evaluation_source_query_count_" + uuid.NewString()
	require.NoError(t, f.db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "career_document_versions" {
			versionReads++
		}
	}))
	defer f.db.Callback().Query().Remove(callback)
	got, e := r.Get(ctx, v.ID, 0)
	require.NoError(t, e)
	require.Len(t, got.Evidence, 4)
	require.Equal(t, 1, versionReads, "four spans of one source should load its full raw version once")
	_, e = r.Get(ctx, v.ID, 0)
	require.NoError(t, e)
	require.Equal(t, 2, versionReads, "a later operation must reauthorize/reload, never reuse earlier cache")
	// Even a same-source cache hit must compare this item's own pinned hash.
	repo := &careerEvaluationRepository{db: f.db}
	require.NoError(t, repo.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		memo := evaluationSourceMemo{}
		first, _, e := evaluationResolve(tx, s, memo, content.Evidence[0], nil)
		require.NoError(t, e)
		forged := first.Basis
		forged.TextSHA256 = structureDigest("not the real source")
		_, _, e = evaluationResolve(tx, s, memo, content.Evidence[1], &forged)
		require.ErrorIs(t, e, types.ErrCareerConflict)
		second, _, e := evaluationResolve(tx, s, memo, content.Evidence[1], &first.Basis)
		require.NoError(t, e)
		require.Equal(t, "乙", second.Quote)
		return nil
	}))
	require.NoError(t, f.source.Delete(ctx, "job", content.Evidence[0].DocumentID, 1))
	_, e = r.Get(ctx, v.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
