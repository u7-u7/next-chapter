package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func nativePrivatePG(t *testing.T, legacy ...bool) (*structureFixture, interfaces.CareerNativePrivateRepository, context.Context, types.CareerNativePolicyCreate) {
	t.Helper()
	f := structurePG(t, legacy...)
	ctx := careerRepoContext(11, "alice")
	job := f.job(t, ctx, "合成-NATIVE-PRIVATE-CANARY-工作要求")
	return f, NewCareerNativePrivateRepository(f.db), ctx, types.CareerNativePolicyCreate{DocumentKind: "job", DocumentID: job.Document.ID, VersionID: job.Version.ID, RequestKey: structureDigest(uuid.NewString()), ExplicitConfirm: true}
}
func TestCareerNativePrivatePostgresPolicyReplayAndOriginalText(t *testing.T) {
	f, r, ctx, in := nativePrivatePG(t)
	p, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "active", p.Status)
	require.EqualValues(t, 1, p.Generation)
	same, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	require.Equal(t, p.ID, same.ID)
	otherKey := in
	otherKey.RequestKey = structureDigest(uuid.NewString())
	same, e = r.CreatePolicy(ctx, otherKey)
	require.NoError(t, e)
	require.Equal(t, p.ID, same.ID)
	called := false
	require.NoError(t, r.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(tx *gorm.DB, views []types.CareerNativeAuthorizedSource) error {
		called = true
		require.Len(t, views, 1)
		require.Contains(t, views[0].Source.Text, "NATIVE-PRIVATE-CANARY")
		require.Equal(t, in.VersionID, views[0].Binding.VersionID)
		require.Equal(t, structureDigest(views[0].Source.Text), views[0].Binding.TextSHA256)
		raw, e := json.Marshal(views[0])
		require.NoError(t, e)
		require.JSONEq(t, "{}", string(raw))
		for _, format := range []string{"%s", "%+v", "%#v"} {
			require.NotContains(t, fmt.Sprintf(format, views[0]), "CANARY")
			require.Contains(t, fmt.Sprintf(format, views[0]), "redacted")
		}
		return nil
	}))
	require.True(t, called)
	rows, n, e := r.ListPolicies(ctx, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, n)
	require.Len(t, rows, 1)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerNativePolicyReceipt{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}
func TestCareerNativePrivatePostgresScopeAndCapabilityBoundary(t *testing.T) {
	_, r, ctx, in := nativePrivatePG(t)
	p, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.GetPolicy(other, p.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		called := false
		e = r.WithAuthorizedSources(other, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error { called = true; return nil })
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.False(t, called)
		_, e = r.TombstonePolicy(other, p.ID, 1)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	called := false
	require.NoError(t, r.WithAuthorizedSources(ctx, nil, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error { called = true; return nil }))
	require.False(t, called)
	for _, selection := range [][]types.CareerNativeSourceSelection{{{PolicyID: p.ID, Generation: 2}}, {{PolicyID: p.ID, Generation: 1}, {PolicyID: p.ID, Generation: 1}}, {{PolicyID: p.ID, Generation: 1}, {PolicyID: uuid.NewString(), Generation: 1}}} {
		e = r.WithAuthorizedSources(ctx, selection, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error { called = true; return nil })
		require.Error(t, e)
		require.False(t, called)
	}
	keyCtx := types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{FullAccess: true})
	_, e = r.CreatePolicy(keyCtx, in)
	require.Error(t, e)
	bad := in
	bad.ExplicitConfirm = false
	_, e = r.CreatePolicy(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerNativeInvalid)
}
func TestCareerNativePrivatePostgresTombstoneSourceCascadeAndReceipt(t *testing.T) {
	for _, mode := range []string{"source", "explicit", "extraction"} {
		t.Run(mode, func(t *testing.T) {
			f, r, ctx, in := nativePrivatePG(t)
			if mode == "extraction" {
				resume, e := f.source.Write(ctx, careerSourceCommand(types.CareerResume))
				require.NoError(t, e)
				basis := f.basis(t, ctx, resume)
				in.DocumentKind = "resume"
				in.DocumentID = resume.Document.ID
				in.VersionID = resume.Version.ID
				in.ExtractionRunID = basis.Basis.ExtractionRunID
			}
			p, e := r.CreatePolicy(ctx, in)
			require.NoError(t, e)
			if mode == "explicit" {
				p, e = r.TombstonePolicy(ctx, p.ID, 1)
				require.NoError(t, e)
				require.EqualValues(t, 2, p.Generation)
			} else if mode == "source" {
				require.NoError(t, f.source.Delete(ctx, in.DocumentKind, in.DocumentID, 1))
			} else {
				require.NoError(t, f.db.Delete(&types.CareerExtractionOutput{}, "run_id=?", *in.ExtractionRunID).Error)
			}
			got, e := r.GetPolicy(ctx, p.ID)
			require.NoError(t, e)
			require.Equal(t, "tombstoned", got.Status)
			require.EqualValues(t, 2, got.Generation)
			var n int64
			require.NoError(t, f.db.Model(&types.CareerNativeSourceBinding{}).Count(&n).Error)
			require.Zero(t, n)
			var receipt types.CareerNativePolicyReceipt
			require.NoError(t, f.db.Take(&receipt, "request_key=?", in.RequestKey).Error)
			require.Nil(t, receipt.PolicyID)
			require.Empty(t, receipt.Fingerprint)
			_, e = r.CreatePolicy(ctx, in)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			purges, e := r.PendingPurges(ctx, 20)
			require.NoError(t, e)
			require.Len(t, purges, 1)
			require.Equal(t, "pending", purges[0].State)
			require.EqualValues(t, 1, purges[0].TargetGeneration)
			require.EqualValues(t, 2, purges[0].TombstoneGeneration)
			require.Error(t, r.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error {
				t.Fatal("tombstone authorized")
				return nil
			}))
			_, e = r.TombstonePolicy(ctx, p.ID, 2)
			require.NoError(t, e)
			purges, e = r.PendingPurges(ctx, 20)
			require.NoError(t, e)
			require.Len(t, purges, 1)
			require.Error(t, f.db.Exec("UPDATE career_native_source_policies SET status='active',generation=1,tombstoned_at=NULL WHERE id=?", p.ID).Error)
		})
	}
}
func TestCareerNativePrivatePostgresConcurrentCreateAndSourceDelete(t *testing.T) {
	f, r, ctx, in := nativePrivatePG(t)
	parallel := NewCareerNativePrivateRepository(structureParallel(t, f))
	var wg sync.WaitGroup
	ids := make(chan string, 3)
	errs := make(chan error, 3)
	for n := 0; n < 3; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, e := parallel.CreatePolicy(ctx, in)
			if p != nil {
				ids <- p.ID
			}
			errs <- e
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	all := map[string]bool{}
	var id string
	for id = range ids {
		all[id] = true
	}
	require.Len(t, all, 1)
	entered, release := make(chan int, 1), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	authorizedDone := make(chan error, 1)
	deleteDone := make(chan error, 1)
	go func() {
		authorizedDone <- parallel.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: id, Generation: 1}}, func(tx *gorm.DB, _ []types.CareerNativeAuthorizedSource) error {
			var pid int
			e := tx.Raw("SELECT pg_backend_pid()").Scan(&pid).Error
			entered <- pid
			if e != nil {
				return e
			}
			<-release
			return nil
		})
	}()
	winningPID := <-entered
	require.Greater(t, winningPID, 0)
	// Independent connection, using the existing owner-locking source repository.
	source := NewCareerDocumentRepository(structureParallel(t, f))
	go func() { deleteDone <- source.Delete(ctx, in.DocumentKind, in.DocumentID, 1) }()
	// Same deterministic database-lock evidence as the146 lifecycle tests:
	// goroutine start or a fixed sleep cannot establish attempted deletion.
	observer := structureParallel(t, f)
	require.Eventually(t, func() bool {
		var waiting int64
		e := observer.Raw("SELECT count(*) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND ? = ANY(pg_blocking_pids(pid))", winningPID).Scan(&waiting).Error
		return e == nil && waiting > 0
	}, 4*time.Second, 10*time.Millisecond, "source deletion must actually wait on the authorized callback's PG backend")
	unblock()
	require.NoError(t, <-authorizedDone)
	require.NoError(t, <-deleteDone)
	_, e := r.GetPolicy(ctx, id)
	require.NoError(t, e)
	require.Error(t, r.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: id, Generation: 1}}, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error { t.Fatal("late authorization"); return nil }))
}
func TestCareerNativePrivatePostgresCallbackRollbackAndFinalRevalidation(t *testing.T) {
	f, r, ctx, in := nativePrivatePG(t)
	p, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	e = r.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(tx *gorm.DB, _ []types.CareerNativeAuthorizedSource) error {
		return tx.Where("policy_id=?", p.ID).Delete(&types.CareerNativeSourceBinding{}).Error
	})
	require.Error(t, e) // Final policy/source validation catches changes even inside callback.
	active, e := r.GetPolicy(ctx, p.ID)
	require.NoError(t, e)
	require.Equal(t, "active", active.Status)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerNativePurgeIntent{}).Count(&n).Error)
	require.Zero(t, n)
	sentinel := errors.New("synthetic callback abort")
	e = r.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error { return sentinel })
	require.ErrorIs(t, e, sentinel)
}
func TestCareerNativePrivatePostgresMembershipSnapshotAndCleanup(t *testing.T) {
	f, r, ctx, in := nativePrivatePG(t)
	p, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+INTERVAL '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = r.GetPolicy(ctx, p.ID)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.ErrorIs(t, r.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error {
		t.Fatal("old membership authorized")
		return nil
	}), types.ErrCareerForbidden)
	// Live exact owner can revoke stale authority without gaining access to original private source text.
	dead, e := r.TombstonePolicy(ctx, p.ID, 1)
	require.NoError(t, e)
	require.Equal(t, "tombstoned", dead.Status)
}
func TestCareerNativePrivatePostgresImmutabilityDownAndPrivateSQLLogs(t *testing.T) {
	f, r, ctx, in := nativePrivatePG(t, true)
	p, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	require.Error(t, f.db.Exec("UPDATE career_native_source_policies SET subject_id='web_user:bob' WHERE id=?", p.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_native_source_bindings SET text_sha256=? WHERE policy_id=?", strings.Repeat("a", 64), p.ID).Error)
	down, e := os.ReadFile("../../../migrations/versioned/000149_career_native_private_policy.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Exec(string(down)).Error)
	var buf bytes.Buffer
	db := f.db.Session(&gorm.Session{Logger: logger.New(log.New(&buf, "", 0), logger.Config{LogLevel: logger.Info})})
	private := NewCareerNativePrivateRepository(db)
	require.NoError(t, private.WithAuthorizedSources(ctx, []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, func(tx *gorm.DB, views []types.CareerNativeAuthorizedSource) error {
		var ignored string
		return tx.Raw("SELECT ?::text", views[0].Source.Text+" QUERY-CANARY").Scan(&ignored).Error
	}))
	require.NotContains(t, buf.String(), "NATIVE-PRIVATE-CANARY")
	require.NotContains(t, buf.String(), "QUERY-CANARY")
}

func TestCareerNativePrivatePostgresTenantCascadeRemovesMetadataOnly(t *testing.T) {
	for _, tombstone := range []bool{false, true} {
		t.Run(fmt.Sprintf("already_tombstoned_%t", tombstone), func(t *testing.T) {
			f, r, ctx, in := nativePrivatePG(t)
			p, e := r.CreatePolicy(ctx, in)
			require.NoError(t, e)
			if tombstone {
				_, e = r.TombstonePolicy(ctx, p.ID, 1)
				require.NoError(t, e)
				pending, e := r.PendingPurges(ctx, 10)
				require.NoError(t, e)
				require.Len(t, pending, 1)
			}
			require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
			for _, model := range []any{&types.CareerNativePolicy{}, &types.CareerNativeSourceBinding{}, &types.CareerNativePolicyReceipt{}, &types.CareerNativePurgeIntent{}} {
				var n int64
				require.NoError(t, f.db.Model(model).Where("tenant_id=11").Count(&n).Error)
				require.Zero(t, n)
			}
			_, e = r.GetPolicy(ctx, p.ID)
			require.Error(t, e)
			// This deliberately proves only metadata cascade. No independent physical
			// native index exists, and the cascading outbox cannot clean a future one.
		})
	}
}
func TestCareerNativePrivatePostgresEmptyDownUp(t *testing.T) {
	f, r, ctx, in := nativePrivatePG(t, true)
	careerRepositoryMigration(t, f.db, "000154_career_job_files.down.sql")
	down, e := os.ReadFile("../../../migrations/versioned/000149_career_native_private_policy.down.sql")
	require.NoError(t, e)
	up, e := os.ReadFile("../../../migrations/versioned/000149_career_native_private_policy.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	var absent struct{ Name *string }
	require.NoError(t, f.db.Raw("SELECT to_regclass('career_native_source_policies')::text AS name").Scan(&absent).Error)
	require.Nil(t, absent.Name)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(up)).Error }))
	careerRepositoryMigration(t, f.db, "000154_career_job_files.up.sql")
	p, e := r.CreatePolicy(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "active", p.Status)
}
