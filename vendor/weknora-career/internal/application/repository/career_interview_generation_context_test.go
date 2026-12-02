package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// Real PG repository path with synthetic question bytes, not a provider test.
func TestCareerInterviewMemoryHistoricalReadAfterMembershipRestored(t *testing.T) {
	c := contextPG(t)
	r := NewCareerInterviewGenerationRepository(c.f.db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	protocol, e := careerinterviewmodel.PromptDigest("tech", "question")
	require.NoError(t, e)
	issue := types.CareerInterviewIntentIssue{SessionID: c.session.Session.ID, ExpectedRevision: 1, Operation: "question", ModelID: "synthetic-model", ModelDigest: structureDigest("synthetic-config"), ProtocolDigest: protocol, Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", SelectedMemories: []types.CareerInterviewMemorySelection{{MemoryID: c.memory.ID, ExpectedRevision: c.memory.Revision}}, Now: now}
	i, e := r.IssueIntent(c.ctx, issue)
	require.NoError(t, e)
	require.NotNil(t, i.Disclosure)
	confirm := igConfirm(i, issue)
	confirm.CurrentProtocolDigest, e = careerinterviewmodel.ProtocolDigest(i.ModelInput)
	require.NoError(t, e)
	run, e := r.ConfirmIntent(c.ctx, confirm)
	require.NoError(t, e)
	lease, e := r.Claim(context.Background(), run.ID, now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	igSuccess(t, r, lease, now.Add(2*time.Second))
	original, e := r.Output(c.ctx, run.ID)
	require.NoError(t, e)
	require.NoError(t, c.f.db.Exec("UPDATE tenant_members SET status='inactive',updated_at=updated_at+INTERVAL '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = r.GetRun(c.ctx, run.ID)
	require.Error(t, e)
	_, e = r.GetIntent(c.ctx, i.ID)
	require.Error(t, e)
	require.NoError(t, c.f.db.Exec("UPDATE tenant_members SET status='active',updated_at=updated_at+INTERVAL '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
	view, e := r.GetIntent(c.ctx, i.ID)
	require.NoError(t, e)
	require.Equal(t, i.Disclosure, view.Disclosure)
	restored, e := r.GetRun(c.ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "succeeded", restored.Status)
	output, e := r.Output(c.ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, original, output)
	confirm.CurrentModelDigest = ""
	confirm.CurrentProtocolDigest = ""
	replay, e := r.ConfirmIntent(c.ctx, confirm)
	require.NoError(t, e)
	require.Equal(t, run.ID, replay.ID)
	// Recovery does not make the old send binding usable again.
	again, e := r.Claim(context.Background(), run.ID, now.Add(5*time.Second))
	require.NoError(t, e)
	require.Nil(t, again)
	sent, e := r.ConsumeSend(context.Background(), lease.Binding, now.Add(5*time.Second))
	require.NoError(t, e)
	require.False(t, sent)
}
