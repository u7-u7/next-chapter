package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Wait for a real PostgreSQL lock edge, not a sleep or goroutine-start signal.
// The winning repository transaction has already made its uncommitted change.
// Observing that the loser waits on this exact backend proves the order tested.
func interviewCommitWhileWaiting(t *testing.T, observer, winner *gorm.DB, owner context.Context, losing func(context.Context) error) error {
	t.Helper()
	defer winner.Rollback()
	var pid int
	require.NoError(t, winner.Raw("SELECT pg_backend_pid()").Scan(&pid).Error)
	ctx, cancel := context.WithTimeout(owner, 8*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- losing(ctx) }()
	require.Eventually(t, func() bool {
		var n int64
		e := observer.Raw("SELECT count(*) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND ? = ANY(pg_blocking_pids(pid))", pid).Scan(&n).Error
		return e == nil && n > 0
	}, 4*time.Second, 10*time.Millisecond, "loser must reach the winning transaction's database lock")
	require.NoError(t, winner.Commit().Error)
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
		t.Fatal("loser did not finish after lock release")
		return ctx.Err()
	}
}

func TestCareerInterviewStoragePostgresAnswerWinsLifecycleCAS(t *testing.T) {
	for _, op := range []string{"end", "cancel", "delete"} {
		t.Run(op, func(t *testing.T) {
			f, r, ctx, in := interviewPG(t)
			v, e := r.Create(ctx, in)
			require.NoError(t, e)
			q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
			answer := interviewAnswer(q, 2)
			parallel := structureParallel(t, f.structureFixture)
			winner := parallel.Begin()
			require.NoError(t, winner.Error)
			defer winner.Rollback()
			saved, e := NewCareerInterviewRepository(winner).Answer(ctx, v.Session.ID, answer)
			require.NoError(t, e)
			require.EqualValues(t, 3, saved.Session.Revision)
			loser := NewCareerInterviewRepository(parallel)
			e = interviewCommitWhileWaiting(t, parallel, winner, ctx, func(wait context.Context) error {
				switch op {
				case "end":
					_, e := loser.End(wait, v.Session.ID, 2)
					return e
				case "cancel":
					_, e := loser.Cancel(wait, v.Session.ID, 2)
					return e
				default:
					return loser.Delete(wait, v.Session.ID, 2)
				}
			})
			require.ErrorIs(t, e, types.ErrCareerConflict)
			got, e := r.Get(ctx, v.Session.ID)
			require.NoError(t, e)
			require.Equal(t, "active", got.Session.Status)
			require.Len(t, got.Messages, 2)
			replay, e := r.Answer(ctx, v.Session.ID, answer)
			require.NoError(t, e)
			require.Equal(t, saved.Message.ID, replay.Message.ID)
			if op == "end" {
				ended, e := r.End(ctx, v.Session.ID, 3)
				require.NoError(t, e)
				require.Equal(t, "ended", ended.Status)
			}
		})
	}
}

func TestCareerInterviewStoragePostgresLifecycleWinsAnswer(t *testing.T) {
	for _, op := range []string{"end", "cancel", "delete"} {
		t.Run(op, func(t *testing.T) {
			f, r, ctx, in := interviewPG(t)
			v, e := r.Create(ctx, in)
			require.NoError(t, e)
			q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
			answer := interviewAnswer(q, 2)
			expected := int64(2)
			// End is legal only after a full pair. A distinct-key second answer must not
			// append to an already answered question, even if its read waited on End.
			if op == "end" {
				_, e = r.Answer(ctx, v.Session.ID, interviewAnswer(q, 2))
				require.NoError(t, e)
				expected = 3
				answer.ExpectedRevision = 3
			}
			parallel := structureParallel(t, f.structureFixture)
			winner := parallel.Begin()
			require.NoError(t, winner.Error)
			defer winner.Rollback()
			wr := NewCareerInterviewRepository(winner)
			switch op {
			case "end":
				_, e = wr.End(ctx, v.Session.ID, expected)
			case "cancel":
				_, e = wr.Cancel(ctx, v.Session.ID, expected)
			case "delete":
				e = wr.Delete(ctx, v.Session.ID, expected)
			}
			require.NoError(t, e)
			loser := NewCareerInterviewRepository(parallel)
			e = interviewCommitWhileWaiting(t, parallel, winner, ctx, func(wait context.Context) error { _, e := loser.Answer(wait, v.Session.ID, answer); return e })
			want := types.ErrCareerConflict
			if op == "delete" {
				want = types.ErrCareerNotFound
			}
			require.ErrorIs(t, e, want)
			_, e = r.Answer(ctx, v.Session.ID, answer)
			require.ErrorIs(t, e, want)
			var answerReceipts int64
			require.NoError(t, f.db.Model(&types.CareerInterviewReceipt{}).Where("request_key=?", answer.RequestKey).Count(&answerReceipts).Error)
			require.Zero(t, answerReceipts, "losing answer must not leave a receipt")
			if op == "delete" {
				_, e = r.Create(ctx, in)
				require.ErrorIs(t, e, types.ErrCareerNotFound)
				var receipt types.CareerInterviewReceipt
				require.NoError(t, f.db.Where("request_key=?", in.RequestKey).Take(&receipt).Error)
				require.Empty(t, receipt.Fingerprint)
				require.Nil(t, receipt.SessionID)
				require.Nil(t, receipt.MessageID)
				var n int64
				require.NoError(t, f.db.Model(&types.CareerInterviewMessageRecord{}).Where("session_id=?", v.Session.ID).Count(&n).Error)
				require.Zero(t, n)
			} else {
				got, e := r.Get(ctx, v.Session.ID)
				require.NoError(t, e)
				state := "cancelled"
				messages := 1
				if op == "end" {
					state = "ended"
					messages = 2
				}
				require.Equal(t, state, got.Session.Status)
				require.Len(t, got.Messages, messages)
			}
		})
	}
}

func TestCareerInterviewStoragePostgresRevocationWaitRejectsAnswer(t *testing.T) {
	f, r, ctx, in := interviewPG(t)
	v, e := r.Create(ctx, in)
	require.NoError(t, e)
	q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
	answer := interviewAnswer(q, 2)
	parallel := structureParallel(t, f.structureFixture)
	winner := parallel.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	require.NoError(t, winner.Exec("UPDATE tenant_members SET status='inactive',updated_at=CURRENT_TIMESTAMP WHERE tenant_id=11 AND user_id='alice'").Error)
	loser := NewCareerInterviewRepository(parallel)
	e = interviewCommitWhileWaiting(t, parallel, winner, ctx, func(wait context.Context) error { _, e := loser.Answer(wait, v.Session.ID, answer); return e })
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	_, e = r.Answer(ctx, v.Session.ID, answer)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	_, e = r.Create(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	var raw types.CareerInterviewRecord
	require.NoError(t, f.db.Where("id=?", v.Session.ID).Take(&raw).Error)
	require.EqualValues(t, 2, raw.Revision)
	require.Equal(t, "active", raw.Status)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerInterviewMessageRecord{}).Where("session_id=?", v.Session.ID).Count(&n).Error)
	require.EqualValues(t, 1, n)
	require.NoError(t, f.db.Model(&types.CareerInterviewReceipt{}).Where("request_key=?", answer.RequestKey).Count(&n).Error)
	require.Zero(t, n)
}
