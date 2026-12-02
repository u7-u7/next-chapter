package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func agentStorePG(t *testing.T) (*structureFixture, interfaces.CareerAgentRepository, context.Context, *types.CareerAgentSessionRecord, types.CareerAgentStepPrepare, types.CareerNativeIndexHit) {
	t.Helper()
	f, _, ctx, in := answerPG(t)
	r := NewCareerAgentRepository(f.db)
	session, e := r.Create(ctx, types.CareerAgentCreate{Question: in.Question, ModelID: in.ModelID, Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: in.Hits[0].PolicyID, Generation: 1}}, QueryIDs: []string{}})
	require.NoError(t, e)
	return f, r, ctx, session, types.CareerAgentStepPrepare{ModelID: in.ModelID, ModelDigest: in.ModelDigest, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination}, in.Hits[0]
}
func agentStoreBudget(t *testing.T, f *structureFixture) int64 {
	t.Helper()
	var count int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Where("operation='agent'").Count(&count).Error)
	return count
}
func agentStoreRead(hit types.CareerNativeIndexHit) []byte {
	return []byte(fmt.Sprintf(`{"action":"tool","tool":"%s","arguments":{ "source": 1, "start": %d, "end": %d }}`, careeragent.ReadTool, hit.Evidence.Start, hit.Evidence.End))
}
func agentStoreFinal() []byte {
	return []byte(`{"action":"final","answer":{"status":"answered","claims":[{"text":"资料含合成标记。","citations":[{"candidate_id":"c1","start":0,"end":2,"quote":"合成"}]}]}}`)
}
func TestCareerAgentStorePostgresDurableActionObservationAndFinalCitation(t *testing.T) {
	f, r, ctx, session, in, hit := agentStorePG(t)
	require.NoError(t, r.Available(ctx))
	step, e := r.Issue(ctx, session.ID, 1, in)
	require.NoError(t, e)
	require.EqualValues(t, 2, step.SessionRevision)
	require.Equal(t, 1, step.Number)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, session.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Consume(other, step.ID, in.ModelDigest, structureDigest(uuid.NewString()))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	d, e := r.Consume(ctx, step.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.False(t, d.Replayed)
	require.NoError(t, r.Continue(ctx, d.Binding))
	bad := d.Binding
	bad.SessionRevision++
	require.Error(t, r.AcceptModel(ctx, bad, agentStoreRead(hit)))
	require.NoError(t, r.AcceptModel(ctx, d.Binding, agentStoreRead(hit)))
	require.NoError(t, r.AcceptModel(ctx, d.Binding, agentStoreRead(hit)))
	// A fresh connection sees the saved action but no invented observation.
	r = NewCareerAgentRepository(structureParallel(t, f))
	bundle, e := r.Get(ctx, session.ID)
	require.NoError(t, e)
	require.Equal(t, "tool_pending", bundle.Session.Status)
	require.Empty(t, bundle.Steps[0].ObservedJSON)
	replay, e := r.Consume(ctx, step.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.Empty(t, replay.Binding.RunID)
	require.EqualValues(t, 1, agentStoreBudget(t, f))
	observed, e := json.Marshal([]careeragent.Hit{{Source: 1, Citation: hit}})
	require.NoError(t, e)
	forged := hit
	forged.Evidence.Quote = "伪造"
	raw, e := json.Marshal([]careeragent.Hit{{Source: 1, Citation: forged}})
	require.NoError(t, e)
	require.Error(t, r.Observe(ctx, d.Binding, "success", raw))
	require.NoError(t, r.Observe(ctx, d.Binding, "success", observed))
	require.NoError(t, r.Observe(ctx, d.Binding, "success", observed))
	require.Error(t, r.Continue(ctx, d.Binding))
	require.Error(t, r.Observe(ctx, d.Binding, "unavailable", []byte(`[]`)))
	bundle, e = r.Get(ctx, session.ID)
	require.NoError(t, e)
	require.Equal(t, "open", bundle.Session.Status)
	require.EqualValues(t, 3, bundle.Session.Revision)
	step, e = r.Issue(ctx, session.ID, bundle.Session.Revision, in)
	require.NoError(t, e)
	require.Equal(t, 2, step.Number)
	d, e = r.Consume(ctx, step.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.NoError(t, r.AcceptModel(ctx, d.Binding, agentStoreFinal()))
	require.NoError(t, r.AcceptModel(ctx, d.Binding, agentStoreFinal()))
	bundle, e = r.Get(ctx, session.ID)
	require.NoError(t, e)
	require.Equal(t, "answered", bundle.Session.Status)
	require.Len(t, bundle.Citations, 1)
	require.Equal(t, "合成", bundle.Citations[0].Evidence.Quote)
	require.Equal(t, 2, bundle.Citations[0].Evidence.End)
	require.Equal(t, structureDigest("合成"), bundle.Citations[0].Evidence.QuoteSHA256)
	again, e := NewCareerAgentRepository(structureParallel(t, f)).Get(ctx, session.ID)
	require.NoError(t, e)
	require.Equal(t, bundle, again)
	recent, e := r.Recent(ctx)
	require.NoError(t, e)
	require.Len(t, recent, 1)
	for _, value := range []any{*bundle, *session, *step, *d, d.Binding} {
		raw, e := json.Marshal(value)
		require.NoError(t, e)
		require.JSONEq(t, `{}`, string(raw))
		require.NotContains(t, fmt.Sprintf("%#v", value), "合成")
	}
	require.EqualValues(t, 2, agentStoreBudget(t, f))
}
func TestCareerAgentStorePostgresPreviewCASNonceAndSharedFinalBudget(t *testing.T) {
	f, r, ctx, session, in, _ := agentStorePG(t)
	a, e := r.Issue(ctx, session.ID, 1, in)
	require.NoError(t, e)
	_, e = r.Issue(ctx, session.ID, 1, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	b, e := r.Issue(ctx, session.ID, 2, in)
	require.NoError(t, e)
	replay, e := r.Consume(ctx, a.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.Equal(t, "cancelled", replay.Step.Status)
	require.Zero(t, agentStoreBudget(t, f))
	prefs := NewCareerPreferencesRepository(f.db)
	p, e := prefs.Get(ctx)
	require.NoError(t, e)
	p.Preferences.DailyModelCallLimit = 1
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: p.Preferences.CareerPreferenceFields})
	require.NoError(t, e)
	r = NewCareerAgentRepository(structureParallel(t, f))
	key := structureDigest(uuid.NewString())
	var wg sync.WaitGroup
	results := make(chan *types.CareerAgentDispatch, 2)
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); d, e := r.Consume(ctx, b.ID, in.ModelDigest, key); results <- d; errs <- e }()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	sent, replayed := 0, 0
	for d := range results {
		if d.Replayed {
			replayed++
		} else {
			sent++
		}
	}
	require.Equal(t, 1, sent)
	require.Equal(t, 1, replayed)
	require.EqualValues(t, 1, agentStoreBudget(t, f))
	require.NoError(t, r.Delete(ctx, session.ID))
	var receipt types.CareerAgentStepReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", key).Error)
	require.Nil(t, receipt.StepID)
	var steps int64
	require.NoError(t, f.db.Model(&types.CareerAgentStepRecord{}).Count(&steps).Error)
	require.Zero(t, steps)
	_, e = r.Get(ctx, session.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	newSession, e := r.Create(ctx, types.CareerAgentCreate{Question: "新会话", ModelID: in.ModelID, Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: receiptPolicy(t, f), Generation: 1}}, QueryIDs: []string{}})
	require.NoError(t, e)
	c, e := r.Issue(ctx, newSession.ID, 1, in)
	require.NoError(t, e)
	_, e = r.Consume(ctx, c.ID, in.ModelDigest, key)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = r.Consume(ctx, c.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.EqualValues(t, 1, agentStoreBudget(t, f))
	require.Error(t, nativeIndexMigrationFile(t, f, "000165_career_agent_sessions", "down"), "rollback must retain deleted-session nonces and possible-delivery budget")
}
func receiptPolicy(t *testing.T, f *structureFixture) string {
	t.Helper()
	var p types.CareerNativeSourceBinding
	require.NoError(t, f.db.Take(&p).Error)
	return p.PolicyID
}

func TestCareerAgentStorePostgresAnswerAndAgentCompeteForLastBudget(t *testing.T) {
	f, r, ctx, session, in, hit := agentStorePG(t)
	prefs := NewCareerPreferencesRepository(f.db)
	p, e := prefs.Get(ctx)
	require.NoError(t, e)
	p.Preferences.DailyModelCallLimit = 1
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: p.Preferences.CareerPreferenceFields})
	require.NoError(t, e)
	step, e := r.Issue(ctx, session.ID, 1, in)
	require.NoError(t, e)
	answers := NewCareerAnswerRepository(structureParallel(t, f))
	answer, e := answers.Issue(ctx, types.CareerAnswerPrepare{Question: session.Question, ModelID: in.ModelID, ModelDigest: in.ModelDigest, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, Mode: "keyword", Hits: []types.CareerNativeIndexHit{hit}})
	require.NoError(t, e)
	r = NewCareerAgentRepository(structureParallel(t, f))
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, e := r.Consume(ctx, step.ID, in.ModelDigest, structureDigest(uuid.NewString()))
		errs <- e
	}()
	go func() {
		defer wg.Done()
		_, e := answers.Consume(ctx, answer.ID, in.ModelDigest, structureDigest(uuid.NewString()))
		errs <- e
	}()
	wg.Wait()
	close(errs)
	sent, denied := 0, 0
	for e := range errs {
		if e == nil {
			sent++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
			denied++
		}
	}
	require.Equal(t, 1, sent)
	require.Equal(t, 1, denied)
	var reservations int64
	require.NoError(t, f.db.Model(&types.CareerModelRequestReservation{}).Count(&reservations).Error)
	require.EqualValues(t, 1, reservations)
	require.EqualValues(t, 1, agentStoreBudget(t, f)+answerBudget(t, f.db))
}

func TestCareerAgentStorePostgresActiveSendLimitAndExplicitRelease(t *testing.T) {
	f, r, ctx, session, in, hit := agentStorePG(t)
	sessions := []*types.CareerAgentSessionRecord{session}
	for range 2 {
		v, e := r.Create(ctx, types.CareerAgentCreate{Question: session.Question, ModelID: in.ModelID, Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: hit.PolicyID, Generation: 1}}, QueryIDs: []string{}})
		require.NoError(t, e)
		sessions = append(sessions, v)
	}
	steps := []*types.CareerAgentStepRecord{}
	for _, v := range sessions {
		step, e := r.Issue(ctx, v.ID, 1, in)
		require.NoError(t, e)
		steps = append(steps, step)
	}
	for _, v := range steps[:2] {
		_, e := r.Consume(ctx, v.ID, in.ModelDigest, structureDigest(uuid.NewString()))
		require.NoError(t, e)
	}
	_, e := r.Consume(ctx, steps[2].ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerNativeLimit)
	require.EqualValues(t, 2, agentStoreBudget(t, f))
	require.NoError(t, r.Cancel(ctx, sessions[0].ID, 2))
	_, e = r.Consume(ctx, steps[2].ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.EqualValues(t, 3, agentStoreBudget(t, f), "cancellation releases concurrency, never refunds a possible send")
}
func TestCareerAgentStorePostgresPreferenceCredentialCancelAndUnknownFences(t *testing.T) {
	for _, mode := range []string{"preference", "credential", "cancel-before", "cancel-after", "cancel-tool", "unknown", "invalid-output"} {
		t.Run(mode, func(t *testing.T) {
			f, r, ctx, session, in, hit := agentStorePG(t)
			step, e := r.Issue(ctx, session.ID, 1, in)
			require.NoError(t, e)
			if mode == "cancel-before" {
				require.NoError(t, r.Cancel(ctx, session.ID, 2))
				require.NoError(t, r.Cancel(ctx, session.ID, 2))
				v, e := r.Get(ctx, session.ID)
				require.NoError(t, e)
				require.Equal(t, "cancelled", v.Session.Status)
				require.Zero(t, agentStoreBudget(t, f))
				return
			}
			d, e := r.Consume(ctx, step.ID, in.ModelDigest, structureDigest(uuid.NewString()))
			require.NoError(t, e)
			switch mode {
			case "preference":
				prefs := NewCareerPreferencesRepository(f.db)
				p, e := prefs.Get(ctx)
				require.NoError(t, e)
				p.Preferences.DailyModelCallLimit--
				_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: p.Preferences.Revision, CareerPreferenceFields: p.Preferences.CareerPreferenceFields})
				require.NoError(t, e)
			case "credential":
				require.NoError(t, f.db.Exec("INSERT INTO career_model_credentials(tenant_id,subject_id,model_id,revision,mode,encrypted_key,created_at,updated_at) VALUES(11,'web_user:alice','synthetic-chat',1,'blocked',NULL,clock_timestamp(),clock_timestamp())").Error)
			case "cancel-after":
				require.NoError(t, r.Cancel(ctx, session.ID, 2))
			case "cancel-tool":
				require.NoError(t, r.AcceptModel(ctx, d.Binding, agentStoreRead(hit)))
				require.NoError(t, r.Cancel(ctx, session.ID, 2))
			case "unknown":
				require.NoError(t, r.Fail(ctx, d.Binding, "provider_failed"))
				require.NoError(t, r.Fail(ctx, d.Binding, "provider_failed"))
			case "invalid-output":
				require.ErrorIs(t, r.AcceptModel(ctx, d.Binding, []byte(`{"action":"final","answer":{"status":"answered","claims":[]}}`)), types.ErrCareerNativeInvalid)
				require.NoError(t, r.Fail(ctx, d.Binding, "invalid_output"))
			}
			require.Error(t, r.Continue(ctx, d.Binding))
			require.Error(t, r.AcceptModel(ctx, d.Binding, agentStoreFinal()))
			got, e := r.Get(ctx, session.ID)
			require.NoError(t, e)
			require.Empty(t, got.Citations)
			require.EqualValues(t, 1, agentStoreBudget(t, f))
		})
	}
}
func TestCareerAgentStorePostgresSourceAndIdentityCascadeRetainsDeliveryFacts(t *testing.T) {
	for _, mode := range []string{"source", "revoke", "membership", "user", "tenant"} {
		t.Run(mode, func(t *testing.T) {
			f, r, ctx, session, in, hit := agentStorePG(t)
			step, e := r.Issue(ctx, session.ID, 1, in)
			require.NoError(t, e)
			key := structureDigest(uuid.NewString())
			d, e := r.Consume(ctx, step.ID, in.ModelDigest, key)
			require.NoError(t, e)
			require.NoError(t, r.AcceptModel(ctx, d.Binding, agentStoreRead(hit)))
			switch mode {
			case "source":
				require.NoError(t, f.source.Delete(ctx, "job", hit.Source.DocumentID, 1))
			case "revoke":
				_, e = NewCareerNativePrivateRepository(f.db).TombstonePolicy(ctx, hit.PolicyID, 1)
				require.NoError(t, e)
			case "membership":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
			case "user":
				require.NoError(t, f.db.Exec("UPDATE users SET updated_at=updated_at+interval '1 second' WHERE id='alice'").Error)
			case "tenant":
				require.NoError(t, f.db.Exec("UPDATE tenants SET status='suspended' WHERE id=11").Error)
			}
			var n int64
			require.NoError(t, f.db.Model(&types.CareerAgentSessionRecord{}).Count(&n).Error)
			require.Zero(t, n)
			require.NoError(t, f.db.Model(&types.CareerAgentStepRecord{}).Count(&n).Error)
			require.Zero(t, n)
			var receipt types.CareerAgentStepReceipt
			require.NoError(t, f.db.Take(&receipt, "request_key=?", key).Error)
			require.Nil(t, receipt.StepID)
			require.EqualValues(t, 1, agentStoreBudget(t, f))
			require.Error(t, r.Continue(ctx, d.Binding))
			_, e = r.Get(ctx, session.ID)
			require.Error(t, e)
		})
	}
}
func TestCareerAgentStorePostgresMigrationGuardsAndWholeFileRollback(t *testing.T) {
	f, r, ctx, session, in, _ := agentStorePG(t)
	require.Error(t, f.db.Exec("UPDATE career_agent_sessions SET question='changed' WHERE id=?", session.ID).Error)
	require.Error(t, nativeIndexMigrationFile(t, f, "000165_career_agent_sessions", "down"))
	require.NoError(t, r.Delete(ctx, session.ID))
	require.NoError(t, f.db.Exec("CREATE VIEW agent_guarded_dependency_probe AS SELECT id FROM career_agent_steps").Error)
	require.Error(t, nativeIndexMigrationFile(t, f, "000165_career_agent_sessions", "down"))
	var count int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_agent_identity_changed' AND NOT tgisinternal").Scan(&count).Error)
	require.EqualValues(t, 3, count)
	require.NoError(t, f.db.Exec("DROP VIEW agent_guarded_dependency_probe").Error)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000165_career_agent_sessions", "down"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000165_career_agent_sessions", "up"))
	session, e := r.Create(ctx, types.CareerAgentCreate{Question: "过期合成材料", ModelID: in.ModelID, Selections: []types.CareerKnowledgeSearchSelection{{PolicyID: receiptPolicy(t, f), Generation: 1}}, QueryIDs: []string{}})
	require.NoError(t, e)
	step, e := r.Issue(ctx, session.ID, 1, in)
	require.NoError(t, e)
	require.Error(t, f.db.Exec("UPDATE career_agent_steps SET status='sending',send_consumed_at=clock_timestamp(),deadline_at=clock_timestamp()+interval '90 seconds',lease_token=?,request_key=? WHERE id=?", uuid.NewString(), strings.Repeat("a", 64), step.ID).Error)
	// A legitimately inserted expired preview must fail before budget admission.
	expired := *step
	expired.ID = uuid.NewString()
	expired.SessionRevision = 3
	expired.CreatedAt = time.Now().UTC().Add(-10 * time.Minute)
	expired.ExpiresAt = expired.CreatedAt.Add(5 * time.Minute)
	require.NoError(t, r.(*careerAgentRepository).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		current, e := agentSessionFind(tx, s, session.ID)
		if e != nil {
			return e
		}
		if e = tx.Model(step).Updates(map[string]any{"status": "cancelled", "error_code": "cancelled", "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
			return e
		}
		if e = tx.Create(&expired).Error; e != nil {
			return e
		}
		return agentSessionUpdate(tx, current, map[string]any{"head_step_id": expired.ID, "revision": 3})
	}))
	_, e = r.Consume(ctx, expired.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Zero(t, agentStoreBudget(t, f))
	// The database's immutable step fields also prevent extending this expiry.
	require.Error(t, f.db.Exec("UPDATE career_agent_steps SET created_at=clock_timestamp(),expires_at=clock_timestamp()+interval '5 minutes' WHERE id=?", expired.ID).Error)
	// Admit a historical synthetic send through the real nonce/budget guards,
	// with no provider IO. Reopening it must record unknown, never resend.
	require.NoError(t, r.(*careerAgentRepository).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		current, e := agentSessionFind(tx, s, session.ID)
		if e != nil {
			return e
		}
		reason, e := careerAdmitModelRequest(tx, s, "agent", expired.ID, in.ModelID, false)
		if e != nil {
			return e
		}
		if reason != "" {
			return types.ErrCareerConflict
		}
		key := structureDigest(uuid.NewString())
		if e = tx.Create(&types.CareerAgentStepReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, StepID: &expired.ID}).Error; e != nil {
			return e
		}
		sent := expired.CreatedAt.Add(time.Minute)
		if e = tx.Model(&expired).Updates(map[string]any{"status": "sending", "send_consumed_at": sent, "deadline_at": sent.Add(90 * time.Second), "lease_token": uuid.NewString(), "request_key": key}).Error; e != nil {
			return e
		}
		return agentSessionUpdate(tx, current, map[string]any{"status": "sending"})
	}))
	got, e := r.Get(ctx, session.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", got.Session.Status)
	for _, saved := range got.Steps {
		if saved.ID == expired.ID {
			require.Equal(t, "expired", saved.ErrorCode)
		}
	}
	replay, e := r.Consume(ctx, expired.ID, in.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.NoError(t, r.Delete(ctx, session.ID))
	require.EqualValues(t, 1, agentStoreBudget(t, f))
}
