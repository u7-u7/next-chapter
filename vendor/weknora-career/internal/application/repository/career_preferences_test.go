package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"sync"
	"testing"
	"time"
)

// Existing controlled model suites explicitly opt their synthetic owners in.
// Production has no seed/default allowance; an absent preference blocks sends.
func careerSeedModelPreferenceFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	if !db.Migrator().HasTable("career_preferences") {
		careerRepositoryMigration(t, db, "000160_career_preferences_and_request_budget.up.sql")
	}
	if !db.Migrator().HasTable("career_model_credentials") {
		careerRepositoryMigration(t, db, "000161_career_private_model_credentials.up.sql")
	}
	require.NoError(t, db.Exec("SELECT career_install_preferences_guards()").Error)
	require.NoError(t, db.Exec(`INSERT INTO career_preferences(tenant_id,subject_id,revision,allow_model_transmission,allow_interview_memory,daily_model_call_limit,created_at,updated_at)
 SELECT tenant_id,'web_user:'||user_id,1,true,true,10000,clock_timestamp(),clock_timestamp() FROM tenant_members WHERE status='active' ON CONFLICT DO NOTHING`).Error)
}

func TestCareerPreferencesPostgresDefaultsCASAndIsolation(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerPreferencesRepository(f.db)
	v, e := r.Get(ctx)
	require.NoError(t, e)
	require.Zero(t, v.Preferences.Revision)
	require.False(t, v.Preferences.AllowModelTransmission)
	require.Zero(t, v.Usage.RemainingRequests)
	w := types.CareerPreferenceWrite{ExpectedRevision: 0, CareerPreferenceFields: types.CareerPreferenceFields{DailyModelCallLimit: 2}}
	v, e = r.Put(ctx, w)
	require.NoError(t, e)
	require.EqualValues(t, 1, v.Preferences.Revision)
	require.Equal(t, 2, v.Usage.RemainingRequests)
	_, e = r.Put(ctx, w)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		v, e := r.Get(other)
		require.NoError(t, e)
		require.Zero(t, v.Preferences.Revision)
	}
	w.ExpectedRevision = 1
	w.AllowModelTransmission = true
	v, e = r.Put(ctx, w)
	require.NoError(t, e)
	require.EqualValues(t, 2, v.Preferences.Revision)
	require.Error(t, f.db.Exec("DELETE FROM career_preferences WHERE tenant_id=11 AND subject_id='web_user:alice'").Error)
	bad := w
	bad.DailyModelCallLimit = 10001
	_, e = r.Put(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerPreferencesInvalid)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive',updated_at=clock_timestamp() WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = r.Get(ctx)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
}

func TestCareerPreferencesPostgresServerClockDoesNotRejectRevision(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerPreferencesRepository(f.db)
	_, e := r.Put(ctx, types.CareerPreferenceWrite{CareerPreferenceFields: types.CareerPreferenceFields{DailyModelCallLimit: 1}})
	require.NoError(t, e)
	// Reproduce a persisted timestamp ahead of this host without changing the
	// machine clock or weakening the database's monotonic revision guard.
	require.NoError(t, f.db.Exec("UPDATE career_preferences SET revision=revision+1,updated_at=clock_timestamp()+interval '1 second' WHERE tenant_id=11 AND subject_id='web_user:alice'").Error)
	before, e := r.Get(ctx)
	require.NoError(t, e)
	after, e := r.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: before.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{DailyModelCallLimit: 2}})
	require.NoError(t, e)
	require.Equal(t, before.Preferences.Revision+1, after.Preferences.Revision)
	require.False(t, after.Preferences.UpdatedAt.Before(before.Preferences.UpdatedAt))
	require.Equal(t, 2, after.Preferences.DailyModelCallLimit)
}

func TestCareerPreferencesPostgresBudgetOneReservationAndRevocation(t *testing.T) {
	f := generationPG(t)
	ctx, in := f.generationCommand(t)
	r := NewCareerPreferencesRepository(f.db)
	view, e := r.Get(ctx)
	require.NoError(t, e)
	_, e = r.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: view.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 1}})
	require.NoError(t, e)
	run, e := f.generations.Create(ctx, in)
	require.NoError(t, e)
	lease, e := f.generations.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.Error(t, f.db.Exec("UPDATE career_composition_generations SET send_consumed_at=clock_timestamp() WHERE id=?", run.ID).Error, "send marker must not bypass a missing reservation")
	ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, in.ModelDigest, in.PayloadDigest, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, in.ModelDigest, in.PayloadDigest, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	view, e = r.Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, view.Usage.ReservedRequests)
	require.Zero(t, view.Usage.RemainingRequests)
	_, e = r.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: view.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{DailyModelCallLimit: 1}})
	require.NoError(t, e)
	ok, e = f.generations.ContinueSend(context.Background(), run.ID, lease.Token, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	current, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", current.Status)
	require.True(t, current.DeliveryMayHaveOccurred)
	composition, e := f.compositions.Get(ctx, in.CompositionID, 0)
	require.NoError(t, e)
	require.NoError(t, f.source.Delete(ctx, types.CareerResume, composition.Basis.Resume.Source.DocumentID, 1))
	view, e = r.Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, view.Usage.ReservedRequests, "source/run deletion must not refund possible transmission")
}

func TestCareerPreferencesPostgresConcurrentBudgetAndOtherWorkflow(t *testing.T) {
	f := generationPG(t)
	ctx := careerRepoContext(11, "alice")
	prefs := NewCareerPreferencesRepository(f.db)
	v, e := prefs.Get(ctx)
	require.NoError(t, e)
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: v.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 1}})
	require.NoError(t, e)
	type send struct {
		run   *types.CareerGenerationRun
		lease *types.CareerGenerationLease
		input types.CareerGenerationCreate
	}
	items := []send{}
	for range 2 {
		_, in := f.generationCommand(t)
		run, e := f.generations.Create(ctx, in)
		require.NoError(t, e)
		lease, e := f.generations.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
		require.NoError(t, e)
		require.NotNil(t, lease)
		items = append(items, send{run, lease, in})
	}
	r := NewCareerGenerationRepository(structureParallel(t, f.compositionFixture.matchFixture.structureFixture))
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	errs := make(chan error, 2)
	for _, item := range items {
		wg.Add(1)
		go func(item send) {
			defer wg.Done()
			ok, e := r.ConsumeSend(context.Background(), item.run.ID, item.lease.Token, item.input.ModelDigest, item.input.PayloadDigest, item.input.Now.Add(2*time.Second))
			results <- ok
			errs <- e
		}(item)
	}
	wg.Wait()
	close(results)
	close(errs)
	allowed := 0
	for e := range errs {
		require.NoError(t, e)
	}
	for ok := range results {
		if ok {
			allowed++
		}
	}
	require.Equal(t, 1, allowed)
	plans := NewCareerRoadmapRepository(f.db)
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	roadmaps := NewCareerRoadmapGenerationRepository(f.db)
	intent, e := roadmaps.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	row, fresh, e := roadmaps.Confirm(ctx, rgConfirm(intent))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.False(t, fresh)
	require.Equal(t, "capacity_limit", row.SafeCode)
	require.Nil(t, row.ConsumedAt)
	v, e = prefs.Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, v.Usage.ReservedRequests)
}

func TestCareerPreferencesPostgresAbsentPolicyBlocksSend(t *testing.T) {
	f := generationPG(t)
	require.NoError(t, f.db.Exec("INSERT INTO users(id,tenant_id)VALUES('unconfigured',11);INSERT INTO tenant_members(user_id,tenant_id)VALUES('unconfigured',11)").Error)
	ctx, in := f.generationCommandFor(t, careerRepoContext(11, "unconfigured"))
	run, e := f.generations.Create(ctx, in)
	require.NoError(t, e)
	lease, e := f.generations.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, in.ModelDigest, in.PayloadDigest, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	current, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Nil(t, current.SendConsumedAt)
	require.Equal(t, "configuration_changed", current.ErrorCode)
	v, e := NewCareerPreferencesRepository(f.db).Get(ctx)
	require.NoError(t, e)
	require.Zero(t, v.Preferences.Revision)
	require.Zero(t, v.Usage.ReservedRequests)
}

func TestCareerPreferencesPostgresMemoryPermissionBlocksInterview(t *testing.T) {
	c := contextPG(t)
	r := NewCareerInterviewGenerationRepository(c.f.db)
	prefs := NewCareerPreferencesRepository(c.f.db)
	v, e := prefs.Get(c.ctx)
	require.NoError(t, e)
	_, e = prefs.Put(c.ctx, types.CareerPreferenceWrite{ExpectedRevision: v.Preferences.Revision, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, AllowInterviewMemory: false, DailyModelCallLimit: 5}})
	require.NoError(t, e)
	in := types.CareerInterviewIntentIssue{SessionID: c.session.Session.ID, ExpectedRevision: 1, Operation: "question", ModelID: "synthetic-model", ModelDigest: structureDigest("model"), ProtocolDigest: igProtocolDigest(t, "tech", "question"), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Now: time.Now().UTC(), SelectedMemories: []types.CareerInterviewMemorySelection{{MemoryID: c.memory.ID, ExpectedRevision: c.memory.Revision}}}
	intent, e := r.IssueIntent(c.ctx, in)
	require.NoError(t, e)
	confirm := igConfirm(intent, in)
	confirm.CurrentProtocolDigest, e = careerinterviewmodel.ProtocolDigest(intent.ModelInput)
	require.NoError(t, e)
	run, e := r.ConfirmIntent(c.ctx, confirm)
	require.NoError(t, e)
	lease, e := r.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.NotEmpty(t, lease.Input.MemoryContext.Selected)
	ok, e := r.ConsumeSend(context.Background(), lease.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	v, e = prefs.Get(c.ctx)
	require.NoError(t, e)
	require.Zero(t, v.Usage.ReservedRequests)
}

func TestCareerPreferencesPostgresMigrationAndSendBackstop(t *testing.T) {
	f := extractionPG(t)
	// Keep this original 160 repair/rollback proof at its historical three-send
	// boundary. Later send backstops have their own current-schema coverage.
	careerRepositoryMigration(t, f.db, "000175_career_rewrite_reasons.down.sql")
	careerRepositoryMigration(t, f.db, "000174_career_retention.down.sql")
	careerRepositoryMigration(t, f.db, "000173_career_whole_resume_diagnosis.down.sql")
	careerRepositoryMigration(t, f.db, "000172_career_evaluation_runs.down.sql")
	careerRepositoryMigration(t, f.db, "000169_career_memory_usage_policy.down.sql")
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.down.sql")
	careerRepositoryMigration(t, f.db, "000167_career_memory_recall.down.sql")
	careerRepositoryMigration(t, f.db, "000166_career_memory_projections.down.sql")
	careerRepositoryMigration(t, f.db, "000165_career_agent_sessions.down.sql")
	careerRepositoryMigration(t, f.db, "000164_career_private_answers.down.sql")
	careerRepositoryMigration(t, f.db, "000163_career_private_vector_queries.down.sql")
	careerRepositoryMigration(t, f.db, "000162_career_embedding_consent.down.sql")
	require.NoError(t, f.db.Exec("DROP TRIGGER career_preferences_send_guard ON career_composition_generations").Error)
	require.NoError(t, f.db.Exec("SELECT career_install_preferences_guards()").Error)
	var n int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_preferences_send_guard' AND NOT tgisinternal").Scan(&n).Error)
	require.EqualValues(t, 3, n)
	careerRepositoryMigration(t, f.db, "000161_career_private_model_credentials.down.sql")
	careerRepositoryMigration(t, f.db, "000160_career_preferences_and_request_budget.down.sql")
	careerRepositoryMigration(t, f.db, "000160_career_preferences_and_request_budget.up.sql")
	careerRepositoryMigration(t, f.db, "000161_career_private_model_credentials.up.sql")
	require.NoError(t, f.db.Exec("CREATE VIEW preserved_preferences_probe AS SELECT revision FROM career_preferences").Error)
	data, e := os.ReadFile("../../../migrations/versioned/000160_career_preferences_and_request_budget.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(data)).Error }))
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_preferences_send_guard' AND NOT tgisinternal").Scan(&n).Error)
	require.EqualValues(t, 3, n)
}
