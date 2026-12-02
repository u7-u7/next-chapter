package repository

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"os"
	"strings"
	"testing"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdiagnosis"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func diagnosisPG(t *testing.T) (*structureFixture, *careerDiagnosisRepository, context.Context, *types.CareerStructureSource) {
	t.Helper()
	f := structurePG(t)
	careerSeedModelPreferenceFixture(t, f.db)
	ctx := careerRepoContext(11, "alice")
	doc := f.resume(t, ctx)
	source := f.basis(t, ctx, doc)
	return f, NewCareerDiagnosisRepository(f.db).(*careerDiagnosisRepository), ctx, source
}
func diagnosisCreate(t *testing.T, r *careerDiagnosisRepository, ctx context.Context, source *types.CareerStructureSource) (*types.CareerDiagnosisReport, types.CareerDiagnosisCreate) {
	t.Helper()
	profile := types.CareerDiagnosisProfile{ContextWindow: 65536, MaxInputBytes: 60000, CoreBytes: 4096, MaxOutputTokens: 2048}
	plan, e := careerdiagnosis.Plan(&types.CareerDiagnosisSource{Original: source}, profile)
	require.NoError(t, e)
	in := types.CareerDiagnosisCreate{DocumentID: source.Basis.DocumentID, VersionID: source.Basis.VersionID, ExtractionRunID: *source.Basis.ExtractionRunID, Model: types.CareerDiagnosisChoice{ID: "synthetic-model", Provider: "synthetic", ModelName: "SYNTHETIC controlled test", Destination: "https://synthetic.invalid/v1", Profile: profile}, ModelDigest: structureDigest("synthetic diagnosis model"), RequestKey: structureDigest(uuid.NewString()), Plan: plan}
	report, e := r.Create(ctx, in)
	require.NoError(t, e)
	return report, in
}
func diagnosisAdmit(t *testing.T, r *careerDiagnosisRepository, ctx context.Context, report *types.CareerDiagnosisReport, call string) *types.CareerDiagnosisLease {
	t.Helper()
	v, c, _, e := r.Ready(ctx, report.ID, call)
	require.NoError(t, e)
	payload, e := diagnosisDigest(c.Input)
	require.NoError(t, e)
	protocol, e := model.ProtocolDigest(c.Input)
	require.NoError(t, e)
	intent, e := r.Issue(ctx, v.ID, c.ID, v.ModelDigest, payload, protocol, *c.Input)
	require.NoError(t, e)
	key := structureDigest(uuid.NewString())
	rid, cid, e := r.Confirm(ctx, intent.ID, key, v.ModelDigest)
	require.NoError(t, e)
	require.Equal(t, report.ID, rid)
	require.Equal(t, call, cid)
	_, _, e = r.Confirm(ctx, intent.ID, key, "")
	require.NoError(t, e)
	_, _, e = r.Confirm(ctx, intent.ID, structureDigest(uuid.NewString()), "")
	require.ErrorIs(t, e, types.ErrCareerConflict)
	lease, e := r.Claim(context.Background(), call)
	require.NoError(t, e)
	require.NotNil(t, lease)
	consumed, e := r.Consume(context.Background(), call, lease.Token, v.ModelDigest, payload, protocol)
	require.NoError(t, e)
	require.True(t, consumed)
	consumed, e = r.Consume(context.Background(), call, lease.Token, v.ModelDigest, payload, protocol)
	require.NoError(t, e)
	require.False(t, consumed)
	return lease
}
func diagnosisOutput(t *testing.T, lease *types.CareerDiagnosisLease) *types.CareerDiagnosisResult {
	t.Helper()
	input := lease.Call.Input
	ids := []string{}
	for _, child := range input.Children {
		ids = append(ids, child.ID)
	}
	findings := []any{}
	if input.Kind == "leaf" {
		findings = append(findings, map[string]any{"category": "clarity", "message": "SYNTHETIC review this wording", "suggestion": "SYNTHETIC verify original context", "scope": "source", "evidence": []any{map[string]any{"kind": input.Channel, "start": input.Core.Start, "end": input.Core.Start + min(20, len([]rune(input.Text))), "quote": string([]rune(input.Text)[:min(20, len([]rune(input.Text)))])}}})
	}
	raw, e := json.Marshal(map[string]any{"complete": true, "core": input.Core, "child_ids": ids, "summary": "SYNTHETIC checked assigned material, not fact verification", "findings": findings})
	require.NoError(t, e)
	out, e := careerdiagnosis.Validate(input, raw, lease.Source)
	require.NoError(t, e)
	return out
}
func TestCareerDiagnosisPostgresConsentOneSendHistoryIsolationAndDelete(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	report, in := diagnosisCreate(t, r, ctx, source)
	again, e := r.Create(ctx, in)
	require.NoError(t, e)
	require.Equal(t, report.ID, again.ID)
	require.False(t, report.CoverageComplete)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, report.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	lease := diagnosisAdmit(t, r, ctx, report, report.Calls[0].ID)
	require.NoError(t, r.Complete(context.Background(), lease.Call.ID, lease.Token, diagnosisOutput(t, lease), ""))
	report, e = r.Get(ctx, report.ID)
	require.NoError(t, e)
	require.Equal(t, "complete", report.Status)
	require.True(t, report.CoverageComplete)
	require.Equal(t, len([]rune(source.Text)), report.CompletedRunes)
	results, total, e := r.Findings(ctx, report.ID, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	empty, e := r.GetReview(ctx, report.ID, 0)
	require.NoError(t, e)
	require.Equal(t, 0, empty.Revision)
	review, e := r.Review(ctx, report.ID, types.CareerDiagnosisReviewWrite{ExpectedRevision: 0, Decisions: []types.CareerDiagnosisDecision{{FindingID: results[0].ID, Status: "accepted"}}})
	require.NoError(t, e)
	require.Equal(t, 1, review.Revision)
	_, e = r.Review(ctx, report.ID, types.CareerDiagnosisReviewWrite{ExpectedRevision: 0, Decisions: []types.CareerDiagnosisDecision{}})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = r.Review(ctx, report.ID, types.CareerDiagnosisReviewWrite{ExpectedRevision: 1, Decisions: []types.CareerDiagnosisDecision{{FindingID: results[0].ID, Status: "dismissed"}}})
	require.NoError(t, e)
	old, e := r.GetReview(ctx, report.ID, 1)
	require.NoError(t, e)
	require.Equal(t, "accepted", old.Decisions[0].Status)
	require.NoError(t, f.source.Delete(ctx, types.CareerResume, source.Basis.DocumentID, 1))
	require.ErrorIs(t, r.Check(context.Background(), lease.Call.ID, lease.Token), types.ErrCareerNotFound)
	_, e = r.Get(ctx, report.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var body, reservations int64
	require.NoError(t, f.db.Model(&types.CareerDiagnosisCallRecord{}).Count(&body).Error)
	require.Zero(t, body)
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&reservations).Error)
	require.EqualValues(t, 1, reservations)
	down, e := os.ReadFile("../../../migrations/versioned/000173_career_whole_resume_diagnosis.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Exec(string(down)).Error)
}
func TestCareerDiagnosisPostgresCancellationBudgetAndLateResult(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	report, _ := diagnosisCreate(t, r, ctx, source)
	lease := diagnosisAdmit(t, r, ctx, report, report.Calls[0].ID)
	_, e := r.Cancel(ctx, report.ID)
	require.NoError(t, e)
	require.Error(t, r.Check(context.Background(), lease.Call.ID, lease.Token))
	require.NoError(t, r.Complete(context.Background(), lease.Call.ID, lease.Token, diagnosisOutput(t, lease), ""))
	v, e := r.Get(ctx, report.ID)
	require.NoError(t, e)
	require.Equal(t, "cancelled", v.Status)
	require.True(t, v.Calls[0].DeliveryMayHaveOccurred)
	require.Equal(t, "cancelled", v.Calls[0].Status)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&n).Error)
	require.EqualValues(t, 1, n)
	report, _ = diagnosisCreate(t, r, ctx, source)
	lease = diagnosisAdmit(t, r, ctx, report, report.Calls[0].ID)
	prefs := NewCareerPreferencesRepository(f.db)
	p, e := prefs.Get(ctx)
	require.NoError(t, e)
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: false, DailyModelCallLimit: 10000}})
	require.NoError(t, e)
	require.NoError(t, r.Complete(context.Background(), lease.Call.ID, lease.Token, diagnosisOutput(t, lease), ""))
	v, e = r.Get(ctx, report.ID)
	require.NoError(t, e)
	require.False(t, v.CoverageComplete)
	require.Equal(t, "unknown", v.Calls[0].Status)
}
func TestCareerDiagnosisPostgresMigrationEmptyRoundTripAndUnknownNeverRequeued(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	down, e := os.ReadFile("../../../migrations/versioned/000173_career_whole_resume_diagnosis.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(down)).Error)
	careerRepositoryMigration(t, f.db, "000173_career_whole_resume_diagnosis.up.sql")
	report, _ := diagnosisCreate(t, r, ctx, source)
	lease := diagnosisAdmit(t, r, ctx, report, report.Calls[0].ID)
	require.NoError(t, r.Complete(context.Background(), lease.Call.ID, lease.Token, nil, "delivery_unknown"))
	ids, e := r.Pending(context.Background())
	require.NoError(t, e)
	require.NotContains(t, ids, lease.Call.ID)
	v, e := r.Get(ctx, report.ID)
	require.NoError(t, e)
	require.Equal(t, "partial", v.Status)
	require.Equal(t, 1, v.UnknownCalls)
	require.Error(t, f.db.Exec("UPDATE career_diagnosis_calls SET status='queued' WHERE id=?", lease.Call.ID).Error)
}

func TestCareerDiagnosisPostgresWholeSourceAndSelectedReviewRequireAllLeavesAndSummary(t *testing.T) {
	for _, withReview := range []bool{false, true} {
		t.Run(map[bool]string{false: "over_200_original_lines", true: "selected_complete_review"}[withReview], func(t *testing.T) {
			f, r, ctx, source := diagnosisPG(t)
			if !withReview {
				doc := f.resume(t, ctx)
				run, e := f.repo.Create(ctx, f.command(doc))
				require.NoError(t, e)
				lease, e := f.repo.Claim(context.Background(), run.ID, f.now)
				require.NoError(t, e)
				text := strings.Repeat("SYNTHETIC unclassified evidence line 2026\n", 310)
				out := &types.CareerExtractionOutput{Markdown: text, SourceBlocks: []types.CareerExtractionBlock{{Start: 0, End: len([]rune(text)), Locator: types.SourceLocator{Type: "pdf", Page: 1, Mapping: "exact", SourceHash: doc.Version.SHA256}}}, Metadata: map[string]string{"parser": "native-pdf", "coverage": "text_only"}}
				ok, e := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", out, f.now.Add(time.Second))
				require.NoError(t, e)
				require.True(t, ok)
				source, e = f.structures.Basis(ctx, types.CareerResume, doc.Document.ID, doc.Version.ID, &run.ID)
				require.NoError(t, e)
			}
			report, in := diagnosisCreate(t, r, ctx, source)
			if withReview {
				// The selected revision contains an explicit user correction, not an
				// assertion that it was extracted from the immutable original.
				saved, e := f.structures.Create(ctx, types.CareerStructureCreate{Basis: source.Basis, Claims: []types.CareerStructureClaim{structureClaim(source)}, Diagnostics: []types.CareerStructureDiagnostic{}, IdempotencyKey: structureDigest(uuid.NewString())})
				require.NoError(t, e)
				update, e := careerstructure.Review(saved.Claims, []types.CareerStructureClaimInput{{ID: saved.Claims[0].ID, GroupID: saved.Claims[0].GroupID, Kind: saved.Claims[0].Kind, Field: saved.Claims[0].Field, Value: "SYNTHETIC user-reviewed correction", Status: "confirmed", Evidence: []types.CareerStructureEvidenceInput{}}}, source.Basis, source.Text, source.Blocks)
				require.NoError(t, e)
				saved, e = f.structures.Review(ctx, saved.ID, 1, update.Claims, update.Diagnostics)
				require.NoError(t, e)
				in.Review = &types.CareerResumeDiagnosisReviewPin{StructureID: saved.ID, Revision: saved.Revision}
				selected := &types.CareerDiagnosisSource{Original: source, Review: saved}
				in.Plan, e = careerdiagnosis.Plan(selected, in.Model.Profile)
				require.NoError(t, e)
				in.RequestKey = structureDigest(uuid.NewString())
				report, e = r.Create(ctx, in)
				require.NoError(t, e)
				require.Greater(t, report.Plan.ReviewRunes, 0)
				require.Contains(t, report.ReviewText, "SYNTHETIC user-reviewed correction")
			}
			leaves := len(report.Plan.Cores) + len(report.Plan.ReviewCores)
			require.Greater(t, leaves, 1)
			calls := 0
			for report.Status != "complete" {
				var next string
				for _, c := range report.Calls {
					if c.Status == "pending" {
						next = c.ID
						break
					}
				}
				require.NotEmpty(t, next)
				lease := diagnosisAdmit(t, r, ctx, report, next)
				require.False(t, report.CoverageComplete)
				require.NoError(t, r.Complete(context.Background(), next, lease.Token, diagnosisOutput(t, lease), ""))
				calls++
				var e error
				report, e = r.Get(ctx, report.ID)
				require.NoError(t, e)
				require.LessOrEqual(t, calls, 2*leaves-1)
			}
			require.Equal(t, 2*leaves-1, calls)
			require.Equal(t, len([]rune(source.Text)), report.CompletedRunes)
			require.Equal(t, report.Plan.ReviewRunes, report.CompletedReviewRunes)
			require.True(t, report.CoverageComplete)
			var reservations int64
			require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&reservations).Error)
			require.EqualValues(t, calls, reservations)
			current, e := r.Source(ctx, source.Basis.DocumentID, source.Basis.VersionID, *source.Basis.ExtractionRunID, in.Review)
			require.NoError(t, e)
			require.Equal(t, source.Text, current.Original.Text)
			require.Equal(t, source.Basis, current.Original.Basis)
		})
	}
}

func TestCareerDiagnosisPostgresPreviewPinsUnknownAndDeletesUnreadableReport(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	report, _ := diagnosisCreate(t, r, ctx, source)
	deletion := NewCareerDeletionImpactRepository(f.db)
	target := types.CareerDeletionTarget{Kind: "resume", ID: source.Basis.DocumentID, ExpectedRevision: 1, Operation: "delete"}
	before, e := deletion.Preview(ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	lease := diagnosisAdmit(t, r, ctx, report, report.Calls[0].ID)
	require.NoError(t, r.Complete(context.Background(), lease.Call.ID, lease.Token, nil, "delivery_unknown"))
	_, e = deletion.Apply(ctx, types.CareerDeletionApply{PreviewID: before.ID, ExpectedDigest: before.Digest, ExplicitCascadeConsent: true, RequestKey: structureDigest(uuid.NewString())})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale)
	// Simulate a future stored schema, not a public write bypass. Privacy
	// deletion must hash raw JSON and erase it without deserializing it.
	require.NoError(t, f.db.Exec("ALTER TABLE career_diagnosis_reports DISABLE TRIGGER career_diagnosis_report_guard").Error)
	require.NoError(t, f.db.Exec(`UPDATE career_diagnosis_reports SET plan=jsonb_set(plan,'{text_runes}','"future-schema"'::jsonb) WHERE id=?`, report.ID).Error)
	require.NoError(t, f.db.Exec("ALTER TABLE career_diagnosis_reports ENABLE TRIGGER career_diagnosis_report_guard").Error)
	fresh, e := deletion.Preview(ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	require.GreaterOrEqual(t, fresh.Counts.UnknownRuns, 1)
	found := false
	for _, item := range fresh.Items {
		if item.Kind == "diagnosis_report" {
			found = true
			require.True(t, item.DeliveryMayHaveOccurred)
		}
	}
	require.True(t, found)
	result, e := deletion.Apply(ctx, types.CareerDeletionApply{PreviewID: fresh.ID, ExpectedDigest: fresh.Digest, ExplicitCascadeConsent: true, RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	require.True(t, result.Deleted)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerDiagnosisCallRecord{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&count).Error)
	require.EqualValues(t, 1, count)
}
func TestCareerDiagnosisPostgresQueuedIdentityRevocationReleasesReconcileHead(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	report, _ := diagnosisCreate(t, r, ctx, source)
	v, c, _, e := r.Ready(ctx, report.ID, report.Calls[0].ID)
	require.NoError(t, e)
	digest, _ := diagnosisDigest(c.Input)
	protocol, _ := model.ProtocolDigest(c.Input)
	intent, e := r.Issue(ctx, v.ID, c.ID, v.ModelDigest, digest, protocol, *c.Input)
	require.NoError(t, e)
	_, _, e = r.Confirm(ctx, intent.ID, structureDigest(uuid.NewString()), v.ModelDigest)
	require.NoError(t, e)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	ids, e := r.Pending(context.Background())
	require.NoError(t, e)
	require.NotContains(t, ids, c.ID)
	var stored types.CareerDiagnosisCallRecord
	require.NoError(t, f.db.Take(&stored, "id=?", c.ID).Error)
	require.Equal(t, "failed", stored.Status)
	require.Nil(t, stored.SendConsumedAt)
}

// Used only by the external HTTP/controlled-native-transport integration test.
func DiagnosisAcceptanceSource(t *testing.T) (*gorm.DB, context.Context, *types.CareerStructureSource) {
	f, _, ctx, source := diagnosisPG(t)
	return f.db, ctx, source
}

func TestCareerDiagnosisPostgresDatabaseRejectsCompleteInsertAndNegativeReviewOrdinal(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	report, in := diagnosisCreate(t, r, ctx, source)
	var stored types.CareerDiagnosisRecord
	require.NoError(t, f.db.Take(&stored, "id=?", report.ID).Error)
	stored.ID = uuid.NewString()
	stored.Status = "complete"
	e := f.db.Create(&stored).Error
	require.Error(t, e)
	require.Contains(t, e.Error(), "initial shape invalid")
	saved, e := f.structures.Create(ctx, types.CareerStructureCreate{Basis: source.Basis, Claims: []types.CareerStructureClaim{structureClaim(source)}, Diagnostics: []types.CareerStructureDiagnostic{}, IdempotencyKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	in.Review = &types.CareerResumeDiagnosisReviewPin{StructureID: saved.ID, Revision: saved.Revision}
	in.Plan, e = careerdiagnosis.Plan(&types.CareerDiagnosisSource{Original: source, Review: saved}, in.Model.Profile)
	require.NoError(t, e)
	in.RequestKey = structureDigest(uuid.NewString())
	report, e = r.Create(ctx, in)
	require.NoError(t, e)
	core := report.Plan.ReviewCores[len(report.Plan.ReviewCores)-1]
	bad := types.CareerDiagnosisCallRecord{ID: uuid.NewString(), ReportID: report.ID, TenantID: 11, SubjectID: "web_user:alice", ModelID: report.Model.ID, Position: 0, Kind: "leaf", Channel: "user_review", Core: &core, Children: []string{}, Status: "pending", CreatedAt: report.CreatedAt, UpdatedAt: report.CreatedAt}
	e = f.db.Create(&bad).Error
	require.Error(t, e)
	require.Contains(t, e.Error(), "leaf position invalid")
}
func TestCareerDiagnosisPostgresConcurrentFinalBudgetIsPerCall(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	prefs := NewCareerPreferencesRepository(f.db)
	p, e := prefs.Get(ctx)
	require.NoError(t, e)
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 1}})
	require.NoError(t, e)
	leases := []*types.CareerDiagnosisLease{}
	for n := 0; n < 2; n++ {
		report, _ := diagnosisCreate(t, r, ctx, source)
		v, c, _, e := r.Ready(ctx, report.ID, report.Calls[0].ID)
		require.NoError(t, e)
		digest, _ := diagnosisDigest(c.Input)
		protocol, _ := model.ProtocolDigest(c.Input)
		intent, e := r.Issue(ctx, v.ID, c.ID, v.ModelDigest, digest, protocol, *c.Input)
		require.NoError(t, e)
		_, _, e = r.Confirm(ctx, intent.ID, structureDigest(uuid.NewString()), v.ModelDigest)
		require.NoError(t, e)
		lease, e := r.Claim(context.Background(), c.ID)
		require.NoError(t, e)
		require.NotNil(t, lease)
		leases = append(leases, lease)
	}
	parallel := NewCareerDiagnosisRepository(structureParallel(t, f)).(*careerDiagnosisRepository)
	type result struct {
		ok bool
		e  error
	}
	results := make(chan result, 2)
	for i, lease := range leases {
		go func(n int, l *types.CareerDiagnosisLease) {
			repo := r
			if n == 1 {
				repo = parallel
			}
			ok, e := repo.Consume(context.Background(), l.Call.ID, l.Token, l.Report.ModelDigest, l.Call.InputDigest, l.Call.ProtocolDigest)
			results <- result{ok, e}
		}(i, lease)
	}
	accepted := 0
	for n := 0; n < 2; n++ {
		v := <-results
		require.NoError(t, v.e)
		if v.ok {
			accepted++
		}
	}
	require.Equal(t, 1, accepted)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestCareerDiagnosisPostgresKnownIncompleteReplyIsPartialNotDeliveryUnknown(t *testing.T) {
	_, r, ctx, source := diagnosisPG(t)
	report, _ := diagnosisCreate(t, r, ctx, source)
	lease := diagnosisAdmit(t, r, ctx, report, report.Calls[0].ID)
	require.NoError(t, r.Complete(context.Background(), lease.Call.ID, lease.Token, nil, "incomplete_output"))
	current, e := r.Get(ctx, report.ID)
	require.NoError(t, e)
	require.Equal(t, "partial", current.Status)
	require.Equal(t, 0, current.UnknownCalls)
	require.Equal(t, "failed", current.Calls[0].Status)
	require.Equal(t, "incomplete_output", current.Calls[0].SafeCode)
	require.True(t, current.Calls[0].DeliveryMayHaveOccurred)
	require.False(t, current.CoverageComplete)
}

func TestCareerDiagnosisPostgresClaimExpiredConsentAdvancesReportWithoutDelivery(t *testing.T) {
	f, r, ctx, source := diagnosisPG(t)
	report, _ := diagnosisCreate(t, r, ctx, source)
	record, call, _, e := r.Ready(ctx, report.ID, report.Calls[0].ID)
	require.NoError(t, e)
	digest, e := diagnosisDigest(call.Input)
	require.NoError(t, e)
	protocol, e := model.ProtocolDigest(call.Input)
	require.NoError(t, e)
	original, e := r.Issue(ctx, record.ID, call.ID, record.ModelDigest, digest, protocol, *call.Input)
	require.NoError(t, e)
	// Exercise an ordinary valid, shorter server nonce against the real database
	// clock. No guard is disabled, no stored send fact or clock is rewritten.
	at, e := diagnosisNow(f.db)
	require.NoError(t, e)
	short := *original
	short.ID = uuid.NewString()
	short.CreatedAt = at
	short.ExpiresAt = at.Add(2 * time.Second)
	require.NoError(t, f.db.Create(&short).Error)
	_, _, e = r.Confirm(ctx, short.ID, structureDigest(uuid.NewString()), record.ModelDigest)
	require.NoError(t, e)
	require.Eventually(t, func() bool { now, err := diagnosisNow(f.db); return err == nil && !now.Before(short.ExpiresAt) }, 5*time.Second, 20*time.Millisecond)
	lease, e := r.Claim(context.Background(), call.ID)
	require.NoError(t, e)
	require.Nil(t, lease)
	current, e := r.Get(ctx, report.ID)
	require.NoError(t, e)
	require.Equal(t, "partial", current.Status)
	require.False(t, current.CoverageComplete)
	require.Equal(t, "expired", current.Calls[0].Status)
	require.Equal(t, "expired", current.Calls[0].SafeCode)
	require.False(t, current.Calls[0].DeliveryMayHaveOccurred)
	var stored types.CareerDiagnosisCallRecord
	require.NoError(t, f.db.Take(&stored, "id=?", call.ID).Error)
	require.Nil(t, stored.SendConsumedAt)
	require.Nil(t, stored.LeaseToken)
	require.Nil(t, stored.DeadlineAt)
	var reservations int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&reservations).Error)
	require.Zero(t, reservations)
	for n := 0; n < 2; n++ {
		ids, err := r.Pending(context.Background())
		require.NoError(t, err)
		require.NotContains(t, ids, call.ID)
		again, err := r.Get(ctx, report.ID)
		require.NoError(t, err)
		require.Equal(t, current, again)
		duplicate, err := r.Claim(context.Background(), call.ID)
		require.NoError(t, err)
		require.Nil(t, duplicate)
	}
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='diagnosis'").Count(&reservations).Error)
	require.Zero(t, reservations)
}
