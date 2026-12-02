package repository

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	migratedb "github.com/golang-migrate/migrate/v4/database"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func answerPG(t *testing.T) (*structureFixture, interfaces.CareerAnswerRepository, context.Context, types.CareerAnswerPrepare) {
	t.Helper()
	f, policies, ctx, in := nativePrivatePG(t)
	careerSeedModelPreferenceFixture(t, f.db)
	p, e := policies.CreatePolicy(ctx, in)
	require.NoError(t, e)
	var command types.CareerAnswerPrepare
	require.NoError(t, policies.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(_ *gorm.DB, source []types.CareerNativeAuthorizedSource) error {
		v := source[0]
		refs, e := careerstructure.LocateEvidence(v.Source.Basis, v.Source.Text, v.Source.Blocks, []types.CareerStructureEvidenceInput{{Start: 0, End: len([]rune(v.Source.Text))}})
		if e != nil {
			return e
		}
		command = types.CareerAnswerPrepare{Question: "资料说了什么？", Mode: "keyword", ModelID: "synthetic-chat", ModelDigest: strings.Repeat("a", 64), Provider: "openai", ModelName: "synthetic", Destination: "https://synthetic.example", Hits: []types.CareerNativeIndexHit{{PolicyID: p.ID, Generation: 1, Source: v.Source.Basis, Evidence: refs[0], Score: 1}}}
		return nil
	}))
	return f, NewCareerAnswerRepository(f.db), ctx, command
}
func answerOutput() []byte {
	return []byte(`{"status":"answered","claims":[{"text":"资料为合成验收材料。","citations":[{"candidate_id":"c1","start":0,"end":2,"quote":"合成"}]}]}`)
}
func answerBudget(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&types.CareerModelRequestReservation{}).Where("operation='answer'").Count(&count).Error)
	return count
}
func TestCareerAnswerPostgresConsentReplayOriginalQuotesAndDurableRead(t *testing.T) {
	f, r, ctx, in := answerPG(t)
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "awaiting_consent", v.Status)
	require.Len(t, v.Messages, 2)
	require.Contains(t, v.Messages[1].Content, in.Question)
	require.Zero(t, answerBudget(t, f.db))
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.View(other, v.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Consume(other, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	key := structureDigest(uuid.NewString())
	d, e := r.Consume(ctx, v.ID, in.ModelDigest, key)
	require.NoError(t, e)
	require.False(t, d.Replayed)
	require.Equal(t, "sending", d.View.Status)
	require.True(t, d.View.DeliveryMayHaveOccurred)
	require.EqualValues(t, 1, answerBudget(t, f.db))
	require.NoError(t, r.Continue(ctx, d.Binding))
	replay, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.EqualValues(t, 1, answerBudget(t, f.db))
	bad := d.Binding
	bad.LeaseToken = uuid.NewString()
	require.Error(t, r.Complete(ctx, bad, answerOutput(), nil))
	require.NoError(t, r.Complete(ctx, d.Binding, answerOutput(), nil))
	require.NoError(t, r.Complete(ctx, d.Binding, answerOutput(), nil))
	got, e := r.View(ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, "succeeded", got.Status)
	require.Len(t, got.Citations, 1)
	require.Equal(t, "合成", got.Citations[0].Evidence.Quote)
	require.Equal(t, 2, got.Citations[0].Evidence.End)
	require.Equal(t, structureDigest("合成"), got.Citations[0].Evidence.QuoteSHA256)
	require.NotEqual(t, got.Evidence[0].Evidence.End, got.Citations[0].Evidence.End)
	again := NewCareerAnswerRepository(structureParallel(t, f))
	fresh, e := again.View(ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, got, fresh)
	recent, e := again.Recent(ctx)
	require.NoError(t, e)
	require.Len(t, recent, 1)
	require.Equal(t, got.ID, recent[0].ID)
	require.NoError(t, r.Delete(ctx, v.ID))
	_, e = r.View(ctx, v.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.EqualValues(t, 1, answerBudget(t, f.db))
	var receipt types.CareerAnswerReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", key).Error)
	require.Nil(t, receipt.AnswerID)
	second, e := r.Issue(ctx, in)
	require.NoError(t, e)
	_, e = r.Consume(ctx, second.ID, in.ModelDigest, key)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerAnswerPostgresNoEvidenceNeverConsumesOrInventsAnswer(t *testing.T) {
	f, r, ctx, in := answerPG(t)
	in.Hits = []types.CareerNativeIndexHit{}
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "no_evidence", v.Status)
	require.JSONEq(t, `{"status":"insufficient_evidence","claims":[]}`, string(v.Output))
	require.Empty(t, v.Citations)
	d, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.True(t, d.Replayed)
	require.Zero(t, answerBudget(t, f.db))
	require.Error(t, r.Complete(ctx, d.Binding, answerOutput(), nil))
}
func TestCareerAnswerPostgresConcurrentConfirmationAndFinalBudget(t *testing.T) {
	f, _, ctx, in := answerPG(t)
	prefs := NewCareerPreferencesRepository(f.db)
	p, e := prefs.Get(ctx)
	require.NoError(t, e)
	p.Preferences.DailyModelCallLimit = 1
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: p.Preferences.CareerPreferenceFields})
	require.NoError(t, e)
	r := NewCareerAnswerRepository(structureParallel(t, f))
	a, e := r.Issue(ctx, in)
	require.NoError(t, e)
	b, e := r.Issue(ctx, in)
	require.NoError(t, e)
	var wg sync.WaitGroup
	results := make(chan *types.CareerAnswerDispatch, 2)
	errs := make(chan error, 2)
	for _, id := range []string{a.ID, b.ID} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			d, e := r.Consume(ctx, id, in.ModelDigest, structureDigest(uuid.NewString()))
			results <- d
			errs <- e
		}(id)
	}
	wg.Wait()
	close(results)
	close(errs)
	winners, denied := 0, 0
	for d := range results {
		if d != nil && !d.Replayed {
			winners++
		}
	}
	for e := range errs {
		if e != nil {
			require.ErrorIs(t, e, types.ErrCareerConflict)
			denied++
		}
	}
	require.Equal(t, 1, winners)
	require.Equal(t, 1, denied)
	require.EqualValues(t, 1, answerBudget(t, f.db))
}
func TestCareerAnswerPostgresCancelUnknownAndPreferenceFences(t *testing.T) {
	for _, kind := range []string{"cancel-before", "cancel-after", "preference", "credential", "unknown", "invalid-output"} {
		t.Run(kind, func(t *testing.T) {
			f, r, ctx, in := answerPG(t)
			v, e := r.Issue(ctx, in)
			require.NoError(t, e)
			if kind == "cancel-before" {
				v, e = r.Cancel(ctx, v.ID)
				require.NoError(t, e)
				require.Equal(t, "cancelled", v.Status)
				d, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
				require.NoError(t, e)
				require.True(t, d.Replayed)
				require.Zero(t, answerBudget(t, f.db))
				return
			}
			d, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
			require.NoError(t, e)
			switch kind {
			case "cancel-after":
				v, e = r.Cancel(ctx, v.ID)
				require.NoError(t, e)
				require.Equal(t, "cancelled", v.Status)
			case "preference":
				prefs := NewCareerPreferencesRepository(f.db)
				p, e := prefs.Get(ctx)
				require.NoError(t, e)
				p.Preferences.DailyModelCallLimit--
				_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: p.Preferences.CareerPreferenceFields})
				require.NoError(t, e)
			case "credential":
				require.NoError(t, f.db.Exec("INSERT INTO career_model_credentials(tenant_id,subject_id,model_id,revision,mode,encrypted_key,created_at,updated_at) VALUES(11,'web_user:alice','synthetic-chat',1,'blocked',NULL,clock_timestamp(),clock_timestamp())").Error)
			case "unknown":
				require.NoError(t, r.Fail(ctx, v.ID, "provider_failed"))
			case "invalid-output":
				require.ErrorIs(t, r.Complete(ctx, d.Binding, []byte(`{"status":"answered","claims":[]}`), nil), types.ErrCareerNativeInvalid)
				require.NoError(t, r.Fail(ctx, v.ID, "invalid_output"))
			}
			require.Error(t, r.Continue(ctx, d.Binding))
			require.Error(t, r.Complete(ctx, d.Binding, answerOutput(), nil))
			got, e := r.View(ctx, v.ID)
			require.NoError(t, e)
			require.Empty(t, got.Output)
			require.True(t, got.DeliveryMayHaveOccurred)
			require.EqualValues(t, 1, answerBudget(t, f.db))
		})
	}
}
func TestCareerAnswerPostgresSourceAndIdentityInvalidation(t *testing.T) {
	for _, kind := range []string{"source", "policy", "member", "user", "tenant-status", "tenant-delete"} {
		t.Run(kind, func(t *testing.T) {
			f, r, ctx, in := answerPG(t)
			v, e := r.Issue(ctx, in)
			require.NoError(t, e)
			d, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
			require.NoError(t, e)
			require.NoError(t, r.Complete(ctx, d.Binding, answerOutput(), nil))
			switch kind {
			case "source":
				require.NoError(t, f.source.Delete(ctx, "job", in.Hits[0].Source.DocumentID, 1))
			case "policy":
				_, e = NewCareerNativePrivateRepository(f.db).TombstonePolicy(ctx, in.Hits[0].PolicyID, 1)
				require.NoError(t, e)
			case "member":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
			case "user":
				require.NoError(t, f.db.Exec("UPDATE users SET updated_at=updated_at+interval '1 second' WHERE id='alice'").Error)
			case "tenant-status":
				require.NoError(t, f.db.Exec("UPDATE tenants SET status='suspended' WHERE id=11").Error)
			case "tenant-delete":
				require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
			}
			_, e = r.View(ctx, v.ID)
			require.Error(t, e)
			require.Error(t, r.Complete(ctx, d.Binding, answerOutput(), nil))
			var n int64
			require.NoError(t, f.db.Model(&types.CareerAnswerRecord{}).Count(&n).Error)
			require.Zero(t, n)
			require.NoError(t, f.db.Model(&types.CareerAnswerSource{}).Count(&n).Error)
			require.Zero(t, n)
			if kind != "tenant-delete" {
				require.EqualValues(t, 1, answerBudget(t, f.db))
				var receipt types.CareerAnswerReceipt
				require.NoError(t, f.db.Take(&receipt).Error)
				require.Nil(t, receipt.AnswerID)
			}
		})
	}
}
func TestCareerAnswerPostgresMigrationGuardsAndExpiredConsent(t *testing.T) {
	f, r, ctx, in := answerPG(t)
	// Exercise the historical answer rollback at its own schema boundary.
	require.NoError(t, nativeIndexMigrationFile(t, f, "000165_career_agent_sessions", "down"))
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.Error(t, f.db.Exec("UPDATE career_answers SET question='changed' WHERE id=?", v.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_answers SET status='sending',send_consumed_at=clock_timestamp(),deadline_at=clock_timestamp()+interval '90 seconds',lease_token=?,request_key=? WHERE id=?", uuid.NewString(), structureDigest(uuid.NewString()), v.ID).Error)
	var row types.CareerAnswerRecord
	require.NoError(t, f.db.Take(&row, "id=?", v.ID).Error)
	row.ID = uuid.NewString()
	row.CreatedAt = time.Now().UTC().Add(-10 * time.Minute)
	row.ExpiresAt = row.CreatedAt.Add(5 * time.Minute)
	require.NoError(t, f.db.Create(&row).Error)
	dep := types.CareerAnswerSource{AnswerID: row.ID, PolicyID: in.Hits[0].PolicyID, TenantID: 11, SubjectID: "web_user:alice", Generation: 1}
	require.NoError(t, f.db.Create(&dep).Error)
	_, e = r.Consume(ctx, row.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Zero(t, answerBudget(t, f.db))
	row.ID = uuid.NewString()
	row.Status = "unknown"
	now := time.Now().UTC()
	row.SendConsumedAt = &now
	deadline := now.Add(90 * time.Second)
	row.DeadlineAt = &deadline
	row.CompletedAt = &now
	key, lease := structureDigest(uuid.NewString()), uuid.NewString()
	row.RequestKey = &key
	row.LeaseToken = &lease
	row.ErrorCode = "provider_failed"
	require.Error(t, f.db.Create(&row).Error, "direct initial consumed state cannot bypass budget")
	raw, e := json.Marshal(v)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "web_user:alice")
	require.Error(t, nativeIndexMigrationFile(t, f, "000164_career_private_answers", "down"))
	var rows []types.CareerAnswerRecord
	require.NoError(t, f.db.Find(&rows).Error)
	for _, row := range rows {
		require.NoError(t, r.Delete(ctx, row.ID))
	}
	require.NoError(t, f.db.Exec("CREATE VIEW answer_guarded_dependency_probe AS SELECT id FROM career_answers").Error)
	require.Error(t, nativeIndexMigrationFile(t, f, "000164_career_private_answers", "down"))
	var guards int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_answer_identity_changed' AND NOT tgisinternal").Scan(&guards).Error)
	require.EqualValues(t, 3, guards, "failed whole-file DOWN must roll back earlier trigger drops")
	require.NoError(t, f.db.Exec("DROP VIEW answer_guarded_dependency_probe").Error)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000164_career_private_answers", "down"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000164_career_private_answers", "up"))
	_, e = r.Issue(ctx, in)
	require.NoError(t, e)
}

func TestCareerAnswerPostgresExtractionDeletionInvalidatesStoredAnswer(t *testing.T) {
	f, r, ctx, in := answerPG(t)
	doc, e := f.source.Write(ctx, careerSourceCommand("resume"))
	require.NoError(t, e)
	basis := f.basis(t, ctx, doc)
	p, e := NewCareerNativePrivateRepository(f.db).CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: "resume", DocumentID: doc.Document.ID, VersionID: doc.Version.ID, ExtractionRunID: basis.Basis.ExtractionRunID, ExplicitConfirm: true, RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	refs, e := careerstructure.LocateEvidence(basis.Basis, basis.Text, basis.Blocks, []types.CareerStructureEvidenceInput{{Start: 0, End: min(len([]rune(basis.Text)), 512)}})
	require.NoError(t, e)
	in.Hits = []types.CareerNativeIndexHit{{PolicyID: p.ID, Generation: 1, Source: basis.Basis, Evidence: refs[0], Score: 1}}
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	d, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	quote := string([]rune(refs[0].Quote)[:2])
	raw, e := json.Marshal(map[string]any{"status": "answered", "claims": []any{map[string]any{"text": "资料存在此片段。", "citations": []any{map[string]any{"candidate_id": "c1", "start": 0, "end": 2, "quote": quote}}}}})
	require.NoError(t, e)
	require.NoError(t, r.Complete(ctx, d.Binding, raw, nil))
	require.NoError(t, f.db.Delete(&types.CareerExtractionOutput{}, "run_id=?", *basis.Basis.ExtractionRunID).Error)
	_, e = r.View(ctx, v.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.EqualValues(t, 1, answerBudget(t, f.db))
}

func TestCareerAnswerPostgresDeadlineMaintenance(t *testing.T) {
	f, repo, owner, input := answerPG(t)
	migration := "000177_career_answer_deadlines"
	ctx := context.Background()
	issue := func() *types.CareerAnswerDispatch {
		a, err := repo.Issue(owner, input)
		require.NoError(t, err)
		d, err := repo.Consume(owner, a.ID, input.ModelDigest, structureDigest(uuid.NewString()))
		require.NoError(t, err)
		return d
	}
	expired := issue()
	// Advance only the test lease in its isolated schema. Production uses the
	// database deadline and the immutable completion guard.
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`ALTER TABLE career_answers DISABLE TRIGGER career_answer_guard;
			UPDATE career_answers SET created_at=created_at-interval '2 minutes',
				expires_at=expires_at-interval '2 minutes', send_consumed_at=send_consumed_at-interval '2 minutes',
				deadline_at=deadline_at-interval '2 minutes' WHERE status='sending';
			ALTER TABLE career_answers ENABLE TRIGGER career_answer_guard`).Error
	}))
	active := issue()
	initial, err := repo.SettleExpiredSending(ctx)
	require.NoError(t, err)
	require.Zero(t, initial, "an older schema keeps its foreground expiry path")
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "up"))
	_, err = repo.SettleExpiredSending(owner)
	require.ErrorIs(t, err, types.ErrCareerForbidden)

	holder := structureParallel(t, f).Begin()
	t.Cleanup(func() { holder.Rollback() })
	var quota types.CareerSourceQuota
	require.NoError(t, holder.Raw("SELECT * FROM career_source_quotas WHERE tenant_id=11 AND subject_id='web_user:alice' FOR UPDATE").Scan(&quota).Error)
	require.Equal(t, "web_user:alice", quota.SubjectID)
	n, err := repo.SettleExpiredSending(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "an owner transaction must not be bypassed")
	require.NoError(t, holder.Rollback().Error)

	type result struct {
		count int64
		err   error
	}
	sweeps := make(chan result, 2)
	other := NewCareerAnswerRepository(structureParallel(t, f))
	for _, worker := range []interfaces.CareerAnswerRepository{repo, other} {
		go func(worker interfaces.CareerAnswerRepository) {
			n, err := worker.SettleExpiredSending(ctx)
			sweeps <- result{n, err}
		}(worker)
	}
	first, second := <-sweeps, <-sweeps
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.EqualValues(t, 1, first.count+second.count)
	var saved types.CareerAnswerRecord
	require.NoError(t, f.db.Take(&saved, "id=?", expired.View.ID).Error)
	require.Equal(t, "unknown", saved.Status, "settled before any public read")
	require.Equal(t, "expired", saved.ErrorCode)
	require.NotNil(t, saved.SendConsumedAt)
	require.NotNil(t, saved.RequestKey)
	require.Empty(t, saved.OutputJSON)
	replay, err := other.Consume(owner, saved.ID, input.ModelDigest, *saved.RequestKey)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.True(t, replay.View.DeliveryMayHaveOccurred)
	require.Equal(t, "unknown", replay.View.Status)
	late := expired.Binding
	late.DeadlineAt = *saved.DeadlineAt
	require.ErrorIs(t, repo.Complete(owner, late, answerOutput(), nil), types.ErrCareerConflict)
	require.NoError(t, repo.Continue(owner, active.Binding))
	require.EqualValues(t, 2, answerBudget(t, f.db))
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "down"))
	require.NoError(t, f.db.Take(&saved, "id=?", expired.View.ID).Error)
	require.Equal(t, "unknown", saved.Status, "rollback drops only the index")
	require.EqualValues(t, 2, answerBudget(t, f.db))
}

func TestCareerAnswerPostgresReportedTokensPreserveSpend(t *testing.T) {
	f, repo, ctx, input := answerPG(t)
	const migration = "000178_career_answer_token_usage"
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "up"))
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "down"))
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "up"))
	answer, err := repo.Issue(ctx, input)
	require.NoError(t, err)
	key := structureDigest(uuid.NewString())
	dispatch, err := repo.Consume(ctx, answer.ID, input.ModelDigest, key)
	require.NoError(t, err)
	counts := &types.CareerAnswerTokenCounts{PromptTokens: 73, CompletionTokens: 12, TotalTokens: 85}
	require.Error(t, f.db.Exec(`INSERT INTO career_answer_token_usage(tenant_id,subject_id,run_id,prompt_tokens,completion_tokens,total_tokens)
		VALUES (11,'web_user:alice',?,73,12,85)`, answer.ID).Error, "a reservation alone does not prove usage")
	require.NoError(t, repo.Complete(ctx, dispatch.Binding, answerOutput(), counts))
	require.NoError(t, repo.Complete(ctx, dispatch.Binding, answerOutput(),
		&types.CareerAnswerTokenCounts{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7}))
	got, err := repo.View(ctx, answer.ID)
	require.NoError(t, err)
	require.Equal(t, counts, got.TokenUsage)
	_, err = repo.View(careerRepoContext(11, "bob"), answer.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	require.Error(t, f.db.Exec("UPDATE career_answer_token_usage SET total_tokens=total_tokens WHERE run_id=?", answer.ID).Error)
	require.Error(t, f.db.Exec("DELETE FROM career_answer_token_usage WHERE run_id=?", answer.ID).Error)
	require.NoError(t, repo.Delete(ctx, answer.ID))
	var facts int64
	require.NoError(t, f.db.Table("career_answer_token_usage").Where("run_id=?", answer.ID).Count(&facts).Error)
	require.EqualValues(t, 1, facts)
	require.EqualValues(t, 1, answerBudget(t, f.db))
	require.Error(t, nativeIndexMigrationFile(t, f, migration, "down"))

	unknown, err := repo.Issue(ctx, input)
	require.NoError(t, err)
	d, err := repo.Consume(ctx, unknown.ID, input.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, err)
	require.NoError(t, repo.Complete(ctx, d.Binding, answerOutput(), &types.CareerAnswerTokenCounts{PromptTokens: 73, TotalTokens: 73}))
	v, err := repo.View(ctx, unknown.ID)
	require.NoError(t, err)
	require.Equal(t, "succeeded", v.Status)
	require.Nil(t, v.TokenUsage, "incomplete counts do not fail or fabricate usage")
	require.NoError(t, f.db.Table("career_answer_token_usage").Count(&facts).Error)
	require.EqualValues(t, 1, facts)
}

func TestCareerAnswerPostgresInvalidOutputUsagePreservesOnlyFacts(t *testing.T) {
	f, repo, ctx, input := answerPG(t)
	const migration = "000180_career_answer_failure_usage"
	for _, file := range []string{"000178_career_answer_token_usage", "000179_career_answer_cost_estimate", migration} {
		require.NoError(t, nativeIndexMigrationFile(t, f, file, "up"))
	}
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "down"))
	require.NoError(t, nativeIndexMigrationFile(t, f, migration, "up"))
	input.RateQuote = &types.CareerAnswerUnitRate{Currency: "USD", PromptMicrosPerMillion: 2_500_000, CompletionMicrosPerMillion: 10_000_000}
	issue := func() *types.CareerAnswerDispatch {
		answer, err := repo.Issue(ctx, input)
		require.NoError(t, err)
		out, err := repo.Consume(ctx, answer.ID, input.ModelDigest, structureDigest(uuid.NewString()))
		require.NoError(t, err)
		return out
	}
	out := issue()
	counts := &types.CareerAnswerTokenCounts{PromptTokens: 73, CompletionTokens: 12, TotalTokens: 85}
	bad := out.Binding
	bad.LeaseToken = uuid.NewString()
	require.ErrorIs(t, repo.FailInvalidOutput(ctx, bad, counts), types.ErrCareerConflict)
	require.NoError(t, repo.FailInvalidOutput(ctx, out.Binding, counts))
	require.NoError(t, repo.FailInvalidOutput(ctx, out.Binding, &types.CareerAnswerTokenCounts{PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3}))
	saved, err := repo.View(ctx, out.View.ID)
	require.NoError(t, err)
	require.Equal(t, "unknown", saved.Status)
	require.Equal(t, "invalid_output", saved.ErrorCode)
	require.Empty(t, saved.Output)
	require.Equal(t, counts, saved.TokenUsage)
	require.Equal(t, input.RateQuote.Estimate(counts), saved.EstimatedCost)
	_, err = repo.View(careerRepoContext(11, "bob"), out.View.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)

	other := issue()
	_, err = repo.Cancel(ctx, other.View.ID)
	require.NoError(t, err)
	require.ErrorIs(t, repo.FailInvalidOutput(ctx, other.Binding, counts), types.ErrCareerConflict)
	cancelled, err := repo.View(ctx, other.View.ID)
	require.NoError(t, err)
	require.Nil(t, cancelled.TokenUsage)

	require.NoError(t, repo.Delete(ctx, out.View.ID))
	var rows int64
	require.NoError(t, f.db.Table("career_answer_token_usage").Where("run_id=? AND response_status='invalid_output' AND currency='USD'", out.View.ID).Count(&rows).Error)
	require.EqualValues(t, 1, rows)
	require.EqualValues(t, 2, answerBudget(t, f.db))
	require.Error(t, nativeIndexMigrationFile(t, f, migration, "down"))
}

func TestCareerAnswerPostgresRollbackFencesUncommittedAccounting(t *testing.T) {
	migrations := []string{
		"000178_career_answer_token_usage", "000179_career_answer_cost_estimate", "000180_career_answer_failure_usage",
	}
	tests := []struct {
		name     string
		retained string
	}{
		{"reported_tokens", "private answer token usage retained"},
		{"rate_quote", "private answer pricing facts retained"},
		{"failed_output_tokens", "private usage for invalid responses retained"},
	}
	for index, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, ctx, input := answerPG(t)
			for _, migration := range migrations[:index+1] {
				require.NoError(t, nativeIndexMigrationFile(t, f, migration, "up"))
			}
			require.NoError(t, nativeIndexMigrationFile(t, f, migrations[index], "down"))
			require.NoError(t, nativeIndexMigrationFile(t, f, migrations[index], "up"))
			counts := &types.CareerAnswerTokenCounts{PromptTokens: 73, CompletionTokens: 12, TotalTokens: 85}
			var id string
			var dispatch *types.CareerAnswerDispatch
			if tc.name != "rate_quote" {
				view, err := repo.Issue(ctx, input)
				require.NoError(t, err)
				id = view.ID
				dispatch, err = repo.Consume(ctx, id, input.ModelDigest, structureDigest(uuid.NewString()))
				require.NoError(t, err)
			}

			writer := structureParallel(t, f).Begin()
			require.NoError(t, writer.Error)
			t.Cleanup(func() { _ = writer.Rollback() })
			transactional := NewCareerAnswerRepository(writer)
			switch tc.name {
			case "rate_quote":
				input.RateQuote = &types.CareerAnswerUnitRate{Currency: "CNY", PromptMicrosPerMillion: 1_000_000}
				issued, err := transactional.Issue(ctx, input)
				require.NoError(t, err)
				id = issued.ID
			case "reported_tokens":
				require.NoError(t, transactional.Complete(ctx, dispatch.Binding, answerOutput(), counts))
			case "failed_output_tokens":
				require.NoError(t, transactional.FailInvalidOutput(ctx, dispatch.Binding, counts))
			}

			// An unlocked check reads only committed rows. An older downgrade
			// can pass that check and wait for the writer only when changing DDL.
			result := make(chan error, 1)
			go func() { result <- nativeIndexMigrationFile(t, f, migrations[index], "down") }()
			var downErr error
			var rejectedBeforeCommit bool
			require.Eventually(t, func() bool {
				select {
				case downErr = <-result:
					rejectedBeforeCommit = true
					return true
				default:
				}
				var waiting bool
				fault := f.db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_locks l
					JOIN pg_class c ON c.oid=l.relation JOIN pg_namespace n ON n.oid=c.relnamespace
					WHERE n.nspname=? AND c.relname IN ('career_answer_token_usage','career_answer_rate_quotes')
					AND NOT l.granted AND l.mode='AccessExclusiveLock')`, f.schema).Scan(&waiting).Error
				return fault == nil && waiting
			}, 8*time.Second, 25*time.Millisecond)
			require.NoError(t, writer.Commit().Error)
			if !rejectedBeforeCommit {
				select {
				case downErr = <-result:
				case <-time.After(8 * time.Second):
					t.Fatal("downgrade remained blocked after the writer committed")
				}
			}
			require.Error(t, downErr, "downgrade must not discard newly committed accounting")
			require.True(t, rejectedBeforeCommit, "downgrade must fail immediately while a ledger writer is active")
			var migrationError migratedb.Error
			require.ErrorAs(t, downErr, &migrationError)
			var pgError *pq.Error
			require.ErrorAs(t, migrationError.OrigErr, &pgError)
			require.Equal(t, pq.ErrorCode("55P03"), pgError.Code)
			require.ErrorContains(t, nativeIndexMigrationFile(t, f, migrations[index], "down"), tc.retained)
			saved, err := repo.View(ctx, id)
			require.NoError(t, err)
			if tc.name == "rate_quote" {
				require.Equal(t, input.RateQuote, saved.RateQuote)
			} else {
				require.Equal(t, counts, saved.TokenUsage)
			}
		})
	}
}

func TestCareerAnswerPostgresDailyUsageAfterDeletion(t *testing.T) {
	f, repo, ctx, input := answerPG(t)
	prefs := NewCareerPreferencesRepository(f.db)
	old, err := prefs.Get(ctx)
	require.NoError(t, err)
	require.Nil(t, old.Usage.Answers)
	for _, migration := range []string{"000178_career_answer_token_usage", "000179_career_answer_cost_estimate", "000180_career_answer_failure_usage"} {
		require.NoError(t, nativeIndexMigrationFile(t, f, migration, "up"))
	}
	reserve := func(rate *types.CareerAnswerUnitRate) *types.CareerAnswerDispatch {
		command := input
		command.RateQuote = rate
		answer, err := repo.Issue(ctx, command)
		require.NoError(t, err)
		out, err := repo.Consume(ctx, answer.ID, input.ModelDigest, structureDigest(uuid.NewString()))
		require.NoError(t, err)
		return out
	}
	high := reserve(&types.CareerAnswerUnitRate{Currency: "USD", PromptMicrosPerMillion: 1_000_000_000, CompletionMicrosPerMillion: 1_000_000_000})
	require.NoError(t, repo.Complete(ctx, high.Binding, answerOutput(), &types.CareerAnswerTokenCounts{PromptTokens: 2_000_000_000, CompletionTokens: 100_000_000, TotalTokens: 2_100_000_000}))
	low := reserve(&types.CareerAnswerUnitRate{Currency: "USD", PromptMicrosPerMillion: 2_500_000, CompletionMicrosPerMillion: 10_000_000})
	require.NoError(t, repo.Complete(ctx, low.Binding, answerOutput(), &types.CareerAnswerTokenCounts{PromptTokens: 73, CompletionTokens: 12, TotalTokens: 85}))
	failed := reserve(&types.CareerAnswerUnitRate{Currency: "CNY"})
	require.NoError(t, repo.FailInvalidOutput(ctx, failed.Binding, &types.CareerAnswerTokenCounts{PromptTokens: 731, CompletionTokens: 41, TotalTokens: 772}))
	unpriced := reserve(nil)
	require.NoError(t, repo.Complete(ctx, unpriced.Binding, answerOutput(), &types.CareerAnswerTokenCounts{PromptTokens: 80, CompletionTokens: 10, TotalTokens: 90}))
	unreported := reserve(nil)
	require.NoError(t, repo.Fail(ctx, unreported.View.ID, "provider_failed"))
	_, err = repo.Issue(ctx, input)
	require.NoError(t, err)
	require.NoError(t, (&careerMatchRepository{f.db}).transaction(ctx, func(tx *gorm.DB, scope types.CareerScope) error {
		reason, err := careerAdmitModelRequest(tx, scope, "interview", uuid.NewString(), input.ModelID, false)
		require.Empty(t, reason)
		return err
	}))

	expected := &types.CareerDailyAnswerUsage{
		ReservedRequests: 5, ReportedRequests: 4, ReportedFailures: 1,
		PromptTokens: 2_000_000_884, CompletionTokens: 100_000_063, TotalTokens: 2_100_000_947,
		Estimates: []types.CareerDailyAnswerEstimate{
			{Currency: "CNY", AmountPicos: "0", Requests: 1},
			{Currency: "USD", AmountPicos: "2100000000302500000", Requests: 2},
		},
	}
	view, err := prefs.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, 6, view.Usage.ReservedRequests)
	require.Equal(t, expected, view.Usage.Answers)
	require.NoError(t, repo.Delete(ctx, high.View.ID))
	unchanged, err := prefs.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, expected, unchanged.Usage.Answers)
	bob, err := prefs.Get(careerRepoContext(11, "bob"))
	require.NoError(t, err)
	require.Zero(t, bob.Usage.Answers.ReportedRequests)
	require.Empty(t, bob.Usage.Answers.Estimates)
	day, err := time.Parse("2006-01-02", view.Usage.UTCDate)
	require.NoError(t, err)
	require.NoError(t, (&careerMatchRepository{f.db}).transaction(ctx, func(tx *gorm.DB, scope types.CareerScope) error {
		prior, err := dailyAnswerUsage(tx, scope, day.AddDate(0, 0, -1).Format("2006-01-02"))
		require.NoError(t, err)
		require.Zero(t, prior.ReservedRequests)
		return nil
	}))
}
