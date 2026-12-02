package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"sync"
	"testing"
	"time"
)

func applicationsPG(t *testing.T, legacy ...bool) (*structureFixture, interfaces.CareerApplicationRepository, context.Context) {
	t.Helper()
	f := structurePG(t, legacy...)
	if careerLegacyFixture(legacy) {
		up, e := os.ReadFile("../../../migrations/versioned/000145_career_applications.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(up)).Error)
	}
	return f, NewCareerApplicationRepository(f.db), careerRepoContext(11, "alice")
}
func applicationFields() types.CareerApplicationFields {
	return types.CareerApplicationFields{Company: "合成公司", Role: "AI 工程师", City: "杭州", Notes: "仅合成私人备注", Stage: "saved"}
}
func applicationKey() string { return structureDigest(uuid.NewString()) }
func applicationItem(kind string) types.CareerApplicationItemFields {
	v := types.CareerApplicationItemFields{Kind: kind, Title: "合成项目", Notes: "私人合成记录"}
	switch kind {
	case "interview":
		v.Interview = &types.CareerInterviewFields{StartsAt: time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), EndsAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC), Timezone: "Asia/Shanghai", Location: "合成地址", Status: "scheduled"}
	case "offer":
		v.Offer = &types.CareerOfferFields{Details: "合成条款", Status: "pending"}
	case "todo":
		v.Todo = &types.CareerTodoFields{Status: "open"}
	}
	return v
}
func TestCareerApplicationsPostgresCRUDCASHistoryAndReplay(t *testing.T) {
	f, r, ctx := applicationsPG(t)
	in := applicationFields()
	key := applicationKey()
	created, e := r.Create(ctx, in, key)
	require.NoError(t, e)
	require.EqualValues(t, 1, created.Revision)
	same, e := r.Create(ctx, in, key)
	require.NoError(t, e)
	require.Equal(t, created.ID, same.ID)
	in.Role = "another"
	_, e = r.Create(ctx, in, key)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	in = applicationFields()
	in.Stage = "applied"
	updated, e := r.Update(ctx, created.ID, 1, in)
	require.NoError(t, e)
	require.EqualValues(t, 2, updated.Revision)
	require.Nil(t, updated.AppliedAt)
	_, e = r.Update(ctx, created.ID, 1, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	in.Stage = "saved"
	updated, e = r.Update(ctx, created.ID, 2, in)
	require.NoError(t, e)
	require.EqualValues(t, 3, updated.Revision)
	rows, total, e := r.List(ctx, "saved", 10, 0)
	require.NoError(t, e)
	require.Len(t, rows, 1)
	require.EqualValues(t, 1, total)
	_, total, e = r.List(ctx, "applied", 10, 0)
	require.NoError(t, e)
	require.Zero(t, total)
	history, total, e := r.History(ctx, created.ID, 10, 0)
	require.NoError(t, e)
	require.Len(t, history, 3)
	require.EqualValues(t, 3, total)
	require.Equal(t, "applied", history[2].FromState)
	require.Equal(t, "saved", history[2].ToState)
	require.Error(t, f.db.Exec("UPDATE career_application_events SET to_state='offer' WHERE id=?", history[0].ID).Error)
	require.ErrorIs(t, r.Delete(ctx, created.ID, 1), types.ErrCareerConflict)
	require.NoError(t, r.Delete(ctx, created.ID, 3))
	_, e = r.Get(ctx, created.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Create(ctx, applicationFields(), key)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var receipt types.CareerApplicationReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", key).Error)
	require.Empty(t, receipt.Fingerprint)
	require.Nil(t, receipt.ApplicationID)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerApplicationEvent{}).Count(&n).Error)
	require.Zero(t, n)
}
func TestCareerApplicationsPostgresItemsKindsIndependentCASAndCascade(t *testing.T) {
	f, r, ctx := applicationsPG(t)
	app, e := r.Create(ctx, applicationFields(), applicationKey())
	require.NoError(t, e)
	for _, kind := range []string{"interview", "offer", "todo"} {
		in := applicationItem(kind)
		key := applicationKey()
		item, e := r.CreateItem(ctx, app.ID, in, key)
		require.NoError(t, e)
		same, e := r.CreateItem(ctx, app.ID, in, key)
		require.NoError(t, e)
		require.Equal(t, item.ID, same.ID)
		_, e = r.CreateItem(ctx, app.ID, applicationItem("todo"), key)
		if kind != "todo" {
			require.ErrorIs(t, e, types.ErrCareerConflict)
		} else {
			require.NoError(t, e)
		}
		switch kind {
		case "interview":
			in.Interview.Status = "completed"
		case "offer":
			in.Offer.Status = "accepted"
		case "todo":
			in.Todo.Status = "done"
		}
		updated, e := r.UpdateItem(ctx, app.ID, item.ID, 1, in)
		require.NoError(t, e)
		require.EqualValues(t, 2, updated.Revision)
		_, e = r.UpdateItem(ctx, app.ID, item.ID, 1, in)
		require.ErrorIs(t, e, types.ErrCareerConflict)
		parent, e := r.Get(ctx, app.ID)
		require.NoError(t, e)
		require.EqualValues(t, 1, parent.Revision)
		require.Equal(t, "saved", parent.Stage)
		require.NoError(t, r.DeleteItem(ctx, app.ID, item.ID, 2))
		_, e = r.CreateItem(ctx, app.ID, in, key)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	_, n, e := r.ListItems(ctx, app.ID, 10, 0)
	require.NoError(t, e)
	require.Zero(t, n)
	history, n, e := r.History(ctx, app.ID, 100, 0)
	require.NoError(t, e)
	require.Len(t, history, 10)
	require.EqualValues(t, 10, n)
	_, e = r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
	require.NoError(t, e)
	require.NoError(t, r.Delete(ctx, app.ID, 1))
	var count int64
	require.NoError(t, f.db.Model(&types.CareerApplicationItem{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Model(&types.CareerApplicationEvent{}).Count(&count).Error)
	require.Zero(t, count)
	var receipts []types.CareerApplicationReceipt
	require.NoError(t, f.db.Find(&receipts).Error)
	for _, v := range receipts {
		require.Empty(t, v.Fingerprint)
		require.Nil(t, v.ItemID)
		require.Nil(t, v.ApplicationID)
	}
}
func TestCareerApplicationsPostgresIsolationRevocationAndParentBinding(t *testing.T) {
	f, r, ctx := applicationsPG(t)
	app, e := r.Create(ctx, applicationFields(), applicationKey())
	require.NoError(t, e)
	item, e := r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, app.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Update(other, app.ID, 1, applicationFields())
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.ErrorIs(t, r.Delete(other, app.ID, 1), types.ErrCareerNotFound)
		_, e = r.GetItem(other, app.ID, item.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.CreateItem(other, app.ID, applicationItem("todo"), applicationKey())
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.UpdateItem(other, app.ID, item.ID, 1, applicationItem("todo"))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.ErrorIs(t, r.DeleteItem(other, app.ID, item.ID, 1), types.ErrCareerNotFound)
		_, _, e = r.History(other, app.ID, 10, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, total, e := r.List(other, "", 10, 0)
		require.NoError(t, e)
		require.Zero(t, total)
	}
	second, e := r.Create(ctx, applicationFields(), applicationKey())
	require.NoError(t, e)
	_, e = r.GetItem(ctx, second.ID, item.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = r.Get(ctx, app.ID)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	_, e = r.UpdateItem(ctx, app.ID, item.ID, 1, applicationItem("todo"))
	require.ErrorIs(t, e, types.ErrCareerForbidden)
}
func TestCareerApplicationsPostgresConcurrentCreateAndCAS(t *testing.T) {
	f, r, ctx := applicationsPG(t)
	parallel := NewCareerApplicationRepository(structureParallel(t, f))
	key := applicationKey()
	var wg sync.WaitGroup
	ids := make(chan string, 6)
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := parallel.Create(ctx, applicationFields(), key)
			errs <- e
			if e == nil {
				ids <- v.ID
			}
		}()
	}
	wg.Wait()
	close(errs)
	close(ids)
	for e := range errs {
		require.NoError(t, e)
	}
	id := ""
	for got := range ids {
		if id == "" {
			id = got
		}
		require.Equal(t, id, got)
	}
	errs = make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := parallel.Update(ctx, id, 1, applicationFields()); errs <- e }()
	}
	wg.Wait()
	close(errs)
	success := 0
	for e := range errs {
		if e == nil {
			success++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
		}
	}
	require.Equal(t, 1, success)
	_, total, e := r.History(ctx, id, 100, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, total)
}
func TestCareerApplicationsPostgresAtomicHistoryFailureAndDownGuard(t *testing.T) {
	f, r, ctx := applicationsPG(t, true)
	require.NoError(t, f.db.Exec(`CREATE FUNCTION synthetic_application_event_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic failure'; END $$; CREATE TRIGGER synthetic_application_event_failure BEFORE INSERT ON career_application_events FOR EACH ROW EXECUTE FUNCTION synthetic_application_event_failure();`).Error)
	key := applicationKey()
	_, e := r.Create(ctx, applicationFields(), key)
	require.Error(t, e)
	var n int64
	for _, model := range []any{&types.CareerApplication{}, &types.CareerApplicationEvent{}, &types.CareerApplicationReceipt{}} {
		require.NoError(t, f.db.Model(model).Count(&n).Error)
		require.Zero(t, n)
	}
	require.NoError(t, f.db.Exec("DROP TRIGGER synthetic_application_event_failure ON career_application_events").Error)
	app, e := r.Create(ctx, applicationFields(), key)
	require.NoError(t, e)
	down, e := os.ReadFile("../../../migrations/versioned/000145_career_applications.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.NoError(t, r.Delete(ctx, app.ID, 1))
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error })) // tombstone retained
}
func TestCareerApplicationsPostgresNormalizedTimeAndUnionValidation(t *testing.T) {
	_, r, ctx := applicationsPG(t)
	in := applicationFields()
	at := time.Date(2026, 11, 1, 16, 30, 0, 123456789, time.FixedZone("synthetic", 8*3600))
	in.AppliedAt = &at
	key := applicationKey()
	app, e := r.Create(ctx, in, key)
	require.NoError(t, e)
	require.Equal(t, time.UTC, app.AppliedAt.Location())
	require.Equal(t, 123456000, app.AppliedAt.Nanosecond())
	normalized := at.UTC().Truncate(time.Microsecond)
	in.AppliedAt = &normalized
	same, e := r.Create(ctx, in, key)
	require.NoError(t, e)
	require.Equal(t, app.ID, same.ID)
	bad := applicationItem("todo")
	bad.Offer = applicationItem("offer").Offer
	_, e = r.CreateItem(ctx, app.ID, bad, applicationKey())
	require.ErrorIs(t, e, types.ErrCareerApplicationInvalid)
	bad = applicationItem("interview")
	bad.Interview.Timezone = "Local"
	_, e = r.CreateItem(ctx, app.ID, bad, applicationKey())
	require.ErrorIs(t, e, types.ErrCareerApplicationInvalid)
	bad = applicationItem("interview")
	bad.Interview.EndsAt = bad.Interview.StartsAt
	_, e = r.CreateItem(ctx, app.ID, bad, applicationKey())
	require.ErrorIs(t, e, types.ErrCareerApplicationInvalid)
	item, e := r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
	require.NoError(t, e)
	_, e = r.UpdateItem(ctx, app.ID, item.ID, 1, applicationItem("offer"))
	require.ErrorIs(t, e, types.ErrCareerApplicationInvalid)
}
func TestCareerApplicationsPostgresCapacityAndPrivacyDeletion(t *testing.T) {
	for _, kind := range []string{"applications", "items", "history", "receipts"} {
		t.Run(kind, func(t *testing.T) {
			f, r, ctx := applicationsPG(t)
			app, e := r.Create(ctx, applicationFields(), applicationKey())
			require.NoError(t, e)
			switch kind {
			case "applications":
				require.NoError(t, f.db.Exec(`INSERT INTO career_applications(id,tenant_id,subject_id,company,role,city,notes,stage,revision,created_at,updated_at) SELECT md5('app'||g)::uuid,11,'web_user:alice','synthetic','role','','','saved',1,now(),now() FROM generate_series(1,499) g`).Error)
				_, e = r.Create(ctx, applicationFields(), applicationKey())
				require.ErrorIs(t, e, types.ErrCareerApplicationLimit)
				require.NoError(t, r.Delete(ctx, app.ID, 1))
				_, e = r.Create(ctx, applicationFields(), applicationKey())
				require.NoError(t, e)
			case "items":
				require.NoError(t, f.db.Exec(`INSERT INTO career_application_items(id,tenant_id,subject_id,application_id,kind,title,notes,todo,revision,created_at,updated_at) SELECT md5('item'||g)::uuid,11,'web_user:alice',?,'todo','synthetic','','{"due_at":null,"status":"open"}'::jsonb,1,now(),now() FROM generate_series(1,200) g`, app.ID).Error)
				_, e = r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
				require.ErrorIs(t, e, types.ErrCareerApplicationLimit)
				rows, total, e := r.ListItems(ctx, app.ID, 100, 0)
				require.NoError(t, e)
				require.EqualValues(t, 200, total)
				require.NoError(t, r.DeleteItem(ctx, app.ID, rows[0].ID, 1))
				_, e = r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
				require.NoError(t, e)
			case "history":
				item, e := r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
				require.NoError(t, e)
				require.NoError(t, f.db.Exec(`INSERT INTO career_application_events(id,tenant_id,subject_id,application_id,entity,action,kind,revision,from_state,to_state,created_at) SELECT md5('event'||g)::uuid,11,'web_user:alice',?,'application','updated','',1,'saved','saved',now() FROM generate_series(1,1998) g`, app.ID).Error)
				_, e = r.Update(ctx, app.ID, 1, applicationFields())
				require.ErrorIs(t, e, types.ErrCareerApplicationLimit)
				unchanged, e := r.Get(ctx, app.ID)
				require.NoError(t, e)
				require.EqualValues(t, 1, unchanged.Revision)
				_, e = r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
				require.ErrorIs(t, e, types.ErrCareerApplicationLimit)
				require.NoError(t, r.DeleteItem(ctx, app.ID, item.ID, 1))
				_, n, e := r.History(ctx, app.ID, 100, 0)
				require.NoError(t, e)
				require.EqualValues(t, 2001, n)
				require.NoError(t, r.Delete(ctx, app.ID, 1))
			case "receipts":
				require.NoError(t, f.db.Exec(`INSERT INTO career_application_receipts(tenant_id,subject_id,request_key,fingerprint,operation) SELECT 11,'web_user:alice',md5('receipt'||g)||md5('key'||g),'','application' FROM generate_series(1,9999) g`).Error)
				_, e = r.Create(ctx, applicationFields(), applicationKey())
				require.ErrorIs(t, e, types.ErrCareerApplicationLimit)
				_, e = r.Update(ctx, app.ID, 1, applicationFields())
				require.NoError(t, e)
				require.NoError(t, r.Delete(ctx, app.ID, 2))
			}
		})
	}
}
func TestCareerApplicationsPostgresDatabaseGuards(t *testing.T) {
	f, r, ctx := applicationsPG(t)
	app, e := r.Create(ctx, applicationFields(), applicationKey())
	require.NoError(t, e)
	// Null union must fail, not pass SQL CHECK's three-valued NULL semantics.
	require.Error(t, f.db.Exec(`INSERT INTO career_application_items(id,tenant_id,subject_id,application_id,kind,title,notes,revision,created_at,updated_at) VALUES(?,11,'web_user:alice',?,'todo','synthetic','',1,now(),now())`, uuid.NewString(), app.ID).Error)
	require.Error(t, f.db.Exec(`INSERT INTO career_application_items(id,tenant_id,subject_id,application_id,kind,title,notes,todo,revision,created_at,updated_at) VALUES(?,11,'web_user:bob',?,'todo','synthetic','','{"due_at":null,"status":"open"}',1,now(),now())`, uuid.NewString(), app.ID).Error)
	require.Error(t, f.db.Exec(`UPDATE career_applications SET subject_id='web_user:bob',revision=2 WHERE id=?`, app.ID).Error)
	item, e := r.CreateItem(ctx, app.ID, applicationItem("todo"), applicationKey())
	require.NoError(t, e)
	require.Error(t, f.db.Exec(`UPDATE career_application_items SET kind='offer',todo=NULL,offer='{"details":"","deadline":null,"status":"pending"}',revision=2 WHERE id=?`, item.ID).Error)
}
func TestCareerApplicationsPostgresEmptyMigrationRoundTrip(t *testing.T) {
	f, _, _ := applicationsPG(t, true)
	down, e := os.ReadFile("../../../migrations/versioned/000145_career_applications.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	up, e := os.ReadFile("../../../migrations/versioned/000145_career_applications.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(up)).Error)
}
