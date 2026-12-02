//go:build career_native_index

package repository

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func evaluationNativePG(t *testing.T) (*matchFixture, interfaces.CareerMemoryRepository, context.Context) {
	t.Helper()
	dsn := os.Getenv("CAREER_NATIVE_INDEX_TEST_POSTGRES_DSN")
	require.NotEmpty(t, dsn, "native evaluation requires an explicit synthetic ParadeDB DSN")
	t.Setenv("CAREER_TEST_POSTGRES_DSN", dsn)
	return memoryPG(t)
}

// The actual installed extension is used, never a fake score/operator. A test
// database may not have enabled it yet; this test-only outer transaction enables
// it and always rolls back, including all extension dependencies it introduced.
func evaluationNativeWithEngine(t *testing.T, f *matchFixture, ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	t.Helper()
	// Reinstalling/rolling back an extension on an already-loaded backend can
	// retain extension OID caches. Give each test-only installation a new pool,
	// while retaining the fixture callbacks used to count real queries and faults.
	pool := structureParallel(t, f.structureFixture)
	sqlDB, e := pool.DB()
	require.NoError(t, e)
	sqlDB.SetMaxOpenConns(1)
	defer func() { require.NoError(t, sqlDB.Close()) }()
	isolated := f.db.Session(&gorm.Session{NewDB: true, Context: context.Background()})
	isolated.Config.ConnPool, isolated.Statement.ConnPool = sqlDB, sqlDB
	outer := isolated.Begin()
	require.NoError(t, outer.Error)
	var info struct {
		Database, Version string
		BackendPID        int `gorm:"column:backend_pid"`
	}
	var extensions []string
	// Register cleanup before assertions so a failed setup cannot retain a tx.
	defer func() { evaluationNativeRollback(t, f, outer, info.BackendPID, extensions) }()
	require.NoError(t, outer.Raw("SELECT current_database() AS database,(SELECT extversion FROM pg_catalog.pg_extension WHERE extname='pg_search') AS version,pg_backend_pid() AS backend_pid").Scan(&info).Error)
	require.NoError(t, outer.Raw("SELECT extname FROM pg_catalog.pg_extension ORDER BY extname").Scan(&extensions).Error)
	require.True(t, info.Database == "postgres" || strings.HasPrefix(info.Database, "career_"), "native fixtures must use the explicitly designated synthetic database")
	if info.Version == "" {
		// pg_search requires public.vector; CASCADE otherwise inherits the
		// fixture search_path and installs vector in its private test schema.
		require.NoError(t, outer.Exec("SET LOCAL search_path TO public").Error)
		require.NoError(t, outer.Exec("CREATE EXTENSION pg_search CASCADE").Error)
		require.NoError(t, outer.Raw("SELECT extversion FROM pg_catalog.pg_extension WHERE extname='pg_search'").Scan(&info.Version).Error)
	}
	require.NoError(t, outer.Exec("SELECT set_config('search_path', ?, true)", f.schema+",public").Error)
	require.Equal(t, "0.25.11", info.Version)
	return (&careerEvaluationRepository{db: outer}).owned(ctx, fn)
}

func evaluationNativeRollback(t *testing.T, f *matchFixture, outer *gorm.DB, backendPID int, extensions []string) {
	t.Helper()
	e := outer.Rollback().Error
	// Cancellation can close the pgx connection before Rollback can issue SQL.
	// Accept that outcome only after an independent connection proves the exact
	// backend has no open transaction and no introduced database objects remain.
	fresh := structureParallel(t, f.structureFixture)
	bounded, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	fresh = fresh.WithContext(bounded)
	if e != nil && !errors.Is(e, gorm.ErrInvalidTransaction) && !errors.Is(e, sql.ErrTxDone) {
		require.Positive(t, backendPID, "cleanup requires the recorded test backend identity")
		var readErr error
		require.Eventually(t, func() bool {
			var ended bool
			readErr = fresh.Raw("SELECT NOT EXISTS(SELECT 1 FROM pg_catalog.pg_stat_activity WHERE pid=? AND xact_start IS NOT NULL)", backendPID).Scan(&ended).Error
			return readErr == nil && ended
		}, 3*time.Second, 20*time.Millisecond, "test backend must be gone or outside any transaction after connection cancellation")
		require.True(t, readErr == nil, "independent transaction-termination verification must succeed")
	}
	evaluationNativeObjectsAbsent(t, fresh)
	var restored []string
	require.NoError(t, fresh.Raw("SELECT extname FROM pg_catalog.pg_extension ORDER BY extname").Scan(&restored).Error)
	if extensions != nil {
		require.Equal(t, extensions, restored, "test-only extension installation and dependencies must roll back")
	}
}

func evaluationNativeMemory(t *testing.T, f *matchFixture, r interfaces.CareerMemoryRepository, ctx context.Context, text string, purposes ...string) *types.CareerMemoryView {
	t.Helper()
	create := memoryCreate()
	create.Content = text
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	v, e = r.Confirm(ctx, v.ID, memoryUsageConfirm(t, f.db, v.Revision, purposes...))
	require.NoError(t, e)
	return v
}

func evaluationNativeObjectsAbsent(t *testing.T, db *gorm.DB) {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM pg_catalog.pg_namespace WHERE nspname LIKE 'career_eval_native_%'").Scan(&n).Error)
	require.Zero(t, n, "no manifest schema, table, or BM25 index may survive")
}

func TestCareerEvaluationNativeFullBatchAndManifestStatistics(t *testing.T) {
	f, memories, ctx := evaluationNativePG(t)
	r := NewCareerEvaluationRepository(f.db)
	a := evaluationNativeMemory(t, f, memories, ctx, "项目 quasar 数据库事务")
	b := evaluationNativeMemory(t, f, memories, ctx, "别的经历 beta")
	content := evaluationMemoryContent(a)
	content.Evidence = append(content.Evidence, evaluationMemoryContent(b).Evidence[0])
	content.Cases = []types.CareerEvaluationCase{}
	for i := range 50 {
		question := "项目"
		if i%2 == 1 {
			question = "utterlyabsenttoken"
		}
		content.Cases = append(content.Cases, types.CareerEvaluationCase{ID: uuid.NewString(), Question: question, AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}, ReferenceAnswer: ""})
	}
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	bob := careerRepoContext(11, "bob")
	other := evaluationNativeMemory(t, f, memories, bob, strings.Repeat("quasar ", 35))
	otherContent := evaluationMemoryContent(other)
	otherContent.Cases[0].Question = "quasar"
	foreign, e := r.Create(bob, evaluationCreate(otherContent))
	require.NoError(t, e)
	var first *types.CareerEvaluationNativeBatch
	var firstBackend int
	created, indexed, searched, dropped := 0, 0, 0, 0
	callback := "evaluation_native_batch_" + uuid.NewString()
	require.NoError(t, f.db.Callback().Raw().Before("gorm:raw").Register(callback, func(tx *gorm.DB) {
		sql := tx.Statement.SQL.String()
		if strings.HasPrefix(sql, "CREATE SCHEMA career_eval_native_") {
			created++
		}
		if strings.HasPrefix(sql, "CREATE INDEX memory_units_bm25") {
			indexed++
		}
		if strings.HasPrefix(sql, "DROP SCHEMA career_eval_native_") {
			dropped++
		}
	}))
	require.NoError(t, f.db.Callback().Row().Before("gorm:row").Register(callback, func(tx *gorm.DB) {
		sql := tx.Statement.SQL.String()
		if strings.HasPrefix(sql, "SELECT c.id,") && strings.Contains(sql, ".memory_units c WHERE") {
			searched++
		}
	}))

	e = evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		require.NoError(t, tx.Raw("SELECT pg_backend_pid()").Scan(&firstBackend).Error)
		first, e = evaluationNativeBatch(tx, s, v.ID, v.Revision, "interview_practice", 2)
		if e != nil {
			return e
		}
		evaluationNativeObjectsAbsent(t, tx)
		return nil
	})
	require.NoError(t, f.db.Callback().Raw().Remove(callback))
	require.NoError(t, f.db.Callback().Row().Remove(callback))
	require.NoError(t, e)
	require.Equal(t, 1, created)
	require.Equal(t, 1, indexed)
	require.Equal(t, 50, searched, "all cases reuse one complete physical manifest")
	require.Equal(t, 1, dropped)
	require.Equal(t, types.CareerEvaluationNativeEngine, first.EngineVersion)
	require.Equal(t, types.CareerEvaluationNativeAlgorithm, first.Algorithm)
	require.Greater(t, first.IndexBuildMS, 0.0)
	require.Len(t, first.Cases, 50)
	for i, c := range first.Cases {
		require.Equal(t, content.Cases[i].ID, c.CaseID)
		require.False(t, math.IsNaN(c.QueryElapsedMS) || math.IsInf(c.QueryElapsedMS, 0))
		require.GreaterOrEqual(t, c.QueryElapsedMS, 0.0)
		if i%2 == 0 {
			require.Len(t, c.Hits, 1)
			require.Equal(t, content.Evidence[0].ID, c.Hits[0].EvidenceID)
			require.Greater(t, c.Hits[0].Score, 0.0, "real pg_search score, not a constant/fallback rank")
		} else {
			require.Empty(t, c.Hits)
			require.NotNil(t, c.Hits)
		}
	}
	// A separate owner's radically different corpus cannot alter the first
	// manifest's IDF/length statistics or consume a selected result's LIMIT.
	require.NoError(t, evaluationNativeWithEngine(t, f, bob, func(tx *gorm.DB, s types.CareerScope) error {
		var backend int
		require.NoError(t, tx.Raw("SELECT pg_backend_pid()").Scan(&backend).Error)
		require.NotEqual(t, firstBackend, backend, "extension reinstall must not reuse a loaded SQL backend")
		out, e := evaluationNativeBatch(tx, s, foreign.ID, 1, "interview_practice", 1)
		if e == nil {
			require.Len(t, out.Cases[0].Hits, 1)
		}
		return e
	}))
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, e := evaluationNativeBatch(tx, s, v.ID, 1, "interview_practice", 2)
		if e != nil {
			return e
		}
		for i := range out.Cases {
			require.Equal(t, first.Cases[i].Hits, out.Cases[i].Hits)
		}
		_, e = evaluationNativeBatch(tx, s, foreign.ID, 1, "interview_practice", 1)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = evaluationNativeBatch(tx, types.CareerScope{TenantID: 11, SubjectID: "web_user:bob"}, v.ID, 1, "interview_practice", 1)
		require.ErrorIs(t, e, types.ErrCareerForbidden)
		return nil
	}))
	short, e := memories.Create(ctx, memoryCreate())
	require.NoError(t, e)
	var until time.Time
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()+interval '250 milliseconds'").Scan(&until).Error)
	short, e = memories.Confirm(ctx, short.ID, types.CareerMemoryConfirm{ExpectedRevision: short.Revision, ExplicitConfirm: true, RequestKey: roadmapKey(), UsagePolicy: &types.CareerMemoryUsagePolicy{Purposes: []string{"learning_plan"}, UseUntil: until.UTC()}})
	require.NoError(t, e)
	expiring, e := r.Create(ctx, evaluationCreate(evaluationMemoryContent(short)))
	require.NoError(t, e)
	require.Eventually(t, func() bool {
		var now time.Time
		require.NoError(t, f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error)
		return !now.Before(until)
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, e := evaluationNativeBatch(tx, s, expiring.ID, 1, "learning_plan", 1)
		require.Nil(t, out)
		require.ErrorIs(t, e, types.ErrCareerConflict)
		return nil
	}))
	evaluationNativeObjectsAbsent(t, f.db)
}

func TestCareerEvaluationNativeCanonicalPoliciesAndHistoricalRevision(t *testing.T) {
	f, memories, ctx := evaluationNativePG(t)
	r := NewCareerEvaluationRepository(f.db)
	a := evaluationNativeMemory(t, f, memories, ctx, "有效项目记录", "learning_plan")
	content := evaluationMemoryContent(a)
	content.Cases[0].Question = "项目"
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	content.Title = "仅修改标注标题"
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, e := evaluationNativeBatch(tx, s, v.ID, 1, "learning_plan", 1)
		require.NoError(t, e)
		require.Len(t, out.Cases[0].Hits, 1)
		for _, purpose := range []string{"interview_practice", "career_coaching"} {
			out, e = evaluationNativeBatch(tx, s, v.ID, 1, purpose, 1)
			require.Nil(t, out)
			require.ErrorIs(t, e, types.ErrCareerConflict)
		}
		evaluationNativeObjectsAbsent(t, tx)
		return nil
	}))
	pending, e := memories.Edit(ctx, a.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: a.Kind, Content: "当前仍待确认的新记录"}, ExpectedRevision: a.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, e := evaluationNativeBatch(tx, s, v.ID, 1, "learning_plan", 1)
		require.Nil(t, out)
		require.ErrorIs(t, e, types.ErrCareerConflict)
		evaluationNativeObjectsAbsent(t, tx)
		return nil
	}))
	_, e = memories.Confirm(ctx, a.ID, memoryUsageConfirm(t, f.db, pending.Revision, "learning_plan"))
	require.NoError(t, e)
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, e := evaluationNativeBatch(tx, s, v.ID, 1, "learning_plan", 1)
		require.Nil(t, out)
		require.ErrorIs(t, e, types.ErrCareerConflict, "reconfirmation must not revive the old pinned revision")
		return nil
	}))
	evaluationNativeObjectsAbsent(t, f.db)
}

func TestCareerEvaluationNativeAllCatalogAndExactQueryBounds(t *testing.T) {
	f, memories, ctx := evaluationNativePG(t)
	r := NewCareerEvaluationRepository(f.db)
	a := evaluationNativeMemory(t, f, memories, ctx, "项目记录")
	content := evaluationMemoryContent(a)
	content.Cases[0].Question = strings.Repeat("界", 1001)
	overlong, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	content.Cases[0].Question = "项目"
	content.Evidence = append(content.Evidence, evaluationContent(t, f.structureFixture, ctx).Evidence[0])
	mixed, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	stored := evaluationConfirmedMemory(t, memories, ctx, memoryCreate())
	storageOnly, e := r.Create(ctx, evaluationCreate(evaluationMemoryContent(stored)))
	require.NoError(t, e)
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		for _, id := range []string{overlong.ID, mixed.ID} {
			out, e := evaluationNativeBatch(tx, s, id, 1, "interview_practice", 1)
			require.Nil(t, out)
			require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
		}
		out, e := evaluationNativeBatch(tx, s, storageOnly.ID, 1, "interview_practice", 1)
		require.Nil(t, out)
		require.ErrorIs(t, e, types.ErrCareerConflict, "private catalog storage does not grant personalization")
		evaluationNativeObjectsAbsent(t, tx)
		return nil
	}))
}

func TestCareerEvaluationNativeSelectedSourceFreshnessAndRetiredRegistry(t *testing.T) {
	f, memories, ctx := evaluationNativePG(t)
	r := NewCareerEvaluationRepository(f.db)
	sources, command := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, command)
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: 1, RequirementID: report.Assessments[0].RequirementID}}
	linked, e := memories.Create(ctx, create)
	require.NoError(t, e)
	linked, e = memories.Confirm(ctx, linked.ID, memoryUsageConfirm(t, f.db, linked.Revision))
	require.NoError(t, e)
	valid := evaluationNativeMemory(t, f, memories, ctx, "仍然有效的项目记录")
	content := evaluationMemoryContent(linked)
	content.Evidence = append(content.Evidence, evaluationMemoryContent(valid).Evidence[0])
	content.Cases[0].AnnotationState = "unlabeled"
	content.Cases[0].RelevantEvidenceIDs = []string{}
	content.Cases[0].Question = "项目"
	v, e := r.Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	content.Evidence = content.Evidence[1:]
	_, e = r.Edit(ctx, v.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	_, e = f.matches.Review(ctx, report.ID, 1, matchSupported(t, sources))
	require.NoError(t, e)
	latest, e := r.Get(ctx, v.ID, 2)
	require.NoError(t, e)
	require.True(t, latest.SourceState.Changed, "full historical registry still reports the retired source's state")
	require.NoError(t, evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, e := evaluationNativeBatch(tx, s, v.ID, 1, "interview_practice", 1)
		require.Nil(t, out)
		require.ErrorIs(t, e, types.ErrCareerConflict, "all units of the requested snapshot must be current")
		out, e = evaluationNativeBatch(tx, s, v.ID, 2, "interview_practice", 1)
		if e != nil {
			return e
		}
		require.Len(t, out.Cases[0].Hits, 1)
		require.Equal(t, content.Evidence[0].ID, out.Cases[0].Hits[0].EvidenceID)
		evaluationNativeObjectsAbsent(t, tx)
		return nil
	}))
}

func TestCareerEvaluationNativeGrantDeadlineInterruptsBuild(t *testing.T) {
	f, _, ctx := evaluationNativePG(t)
	triggered := false
	callback := "evaluation_native_deadline_" + uuid.NewString()
	require.NoError(t, f.db.Callback().Raw().Before("gorm:raw").Register(callback, func(tx *gorm.DB) {
		if !triggered && strings.HasPrefix(tx.Statement.SQL.String(), "CREATE INDEX memory_units_bm25") {
			triggered = true
			// This real server wait runs under the grant-clipped query context.
			// No index/body may commit when the native use window ends mid-build.
			_ = tx.Session(&gorm.Session{NewDB: true}).Exec("SELECT pg_sleep(0.5)").Error
		}
	}))
	e := evaluationNativeWithEngine(t, f, ctx, func(tx *gorm.DB, s types.CareerScope) error {
		memories := NewCareerMemoryRepository(tx)
		pending, e := memories.Create(ctx, memoryCreate())
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		confirmed, e := memories.Confirm(ctx, pending.ID, types.CareerMemoryConfirm{ExpectedRevision: 1, ExplicitConfirm: true, RequestKey: roadmapKey(), UsagePolicy: &types.CareerMemoryUsagePolicy{Purposes: []string{"learning_plan"}, UseUntil: now.Add(250 * time.Millisecond)}})
		if e != nil {
			return e
		}
		view, e := NewCareerEvaluationRepository(tx).Create(ctx, evaluationCreate(evaluationMemoryContent(confirmed)))
		if e != nil {
			return e
		}
		out, e := evaluationNativeBatch(tx, s, view.ID, 1, "learning_plan", 1)
		require.Nil(t, out)
		return e
	})
	require.NoError(t, f.db.Callback().Raw().Remove(callback))
	require.True(t, triggered)
	require.ErrorIs(t, e, context.DeadlineExceeded)
	evaluationNativeObjectsAbsent(t, f.db)
}

func TestCareerEvaluationNativeCancellationAndDriverFailureRollBackAllDDL(t *testing.T) {
	for _, failure := range []string{"cancel_build", "driver_query"} {
		t.Run(failure, func(t *testing.T) {
			f, memories, ctx := evaluationNativePG(t)
			r := NewCareerEvaluationRepository(f.db)
			a := evaluationNativeMemory(t, f, memories, ctx, "PRIVATE_NATIVE_CANARY 项目记录")
			content := evaluationMemoryContent(a)
			content.Cases[0].Question = "项目"
			v, e := r.Create(ctx, evaluationCreate(content))
			require.NoError(t, e)
			call, cancel := context.WithCancel(ctx)
			defer cancel()
			triggered := false
			callback := "evaluation_native_failure_" + uuid.NewString()
			inject := func(tx *gorm.DB) {
				sql := tx.Statement.SQL.String()
				if triggered {
					return
				}
				if failure == "cancel_build" && strings.HasPrefix(sql, "CREATE INDEX memory_units_bm25") {
					triggered = true
					cancel()
				}
				if failure == "driver_query" && strings.HasPrefix(sql, "SELECT c.id,") && strings.Contains(sql, ".memory_units c WHERE") {
					triggered = true
					tx.Statement.SQL.Reset()
					tx.Statement.SQL.WriteString(strings.Replace(sql, "SELECT c.id,", "SELECT private_native_error_canary,", 1))
				}
			}
			require.NoError(t, f.db.Callback().Raw().Before("gorm:raw").Register(callback, inject))
			require.NoError(t, f.db.Callback().Row().Before("gorm:row").Register(callback, inject))
			e = evaluationNativeWithEngine(t, f, call, func(tx *gorm.DB, s types.CareerScope) error {
				out, e := evaluationNativeBatch(tx, s, v.ID, 1, "interview_practice", 1)
				require.Nil(t, out)
				return e
			})
			require.NoError(t, f.db.Callback().Raw().Remove(callback))
			require.NoError(t, f.db.Callback().Row().Remove(callback))
			require.True(t, triggered)
			if failure == "cancel_build" {
				require.ErrorIs(t, e, context.Canceled)
			} else {
				require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
			}
			require.NotContains(t, e.Error(), "private_native_error_canary")
			require.NotContains(t, e.Error(), "PRIVATE_NATIVE_CANARY")
			evaluationNativeObjectsAbsent(t, f.db)
		})
	}
}
