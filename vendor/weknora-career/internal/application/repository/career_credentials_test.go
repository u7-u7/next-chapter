package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"sync"
	"testing"
	"time"
)

const syntheticCredentialKey = "SYNTHETIC-PERSONAL-ONLY-NOT-A-PROVIDER-KEY"

func TestCareerCredentialsPostgresCipherCASAndIsolation(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	f := extractionPG(t)
	r := NewCareerCredentialRepository(f.db)
	ctx := careerRepoContext(11, "alice")
	material, e := r.Resolve(ctx, "model")
	require.NoError(t, e)
	require.Equal(t, "deployment", material.Mode)
	require.Zero(t, material.Revision)
	in := types.CareerCredentialWrite{Mode: "personal", APIKey: syntheticCredentialKey}
	state, e := r.Put(ctx, "model", in)
	require.NoError(t, e)
	require.EqualValues(t, 1, state.Revision)
	_, e = r.Put(ctx, "model", in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	material, e = r.Resolve(ctx, "model")
	require.NoError(t, e)
	require.Equal(t, syntheticCredentialKey, material.APIKey)
	var row types.CareerCredentialRecord
	require.NoError(t, f.db.Take(&row, "model_id=?", "model").Error)
	require.NotContains(t, string(row.EncryptedKey), syntheticCredentialKey)
	require.Greater(t, len(row.EncryptedKey), len(syntheticCredentialKey))
	public, e := json.Marshal(material)
	require.NoError(t, e)
	require.NotContains(t, string(public), syntheticCredentialKey)
	require.NotContains(t, fmt.Sprintf("%+v %#v", material, in), syntheticCredentialKey)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		rows, e := r.List(other)
		require.NoError(t, e)
		require.Empty(t, rows)
		v, e := r.Resolve(other, "model")
		require.NoError(t, e)
		require.Empty(t, v.APIKey)
		require.Zero(t, v.Revision)
	}
	// Moving a ciphertext to another principal/model cannot move its authority.
	forged := row
	forged.SubjectID = "web_user:bob"
	require.NoError(t, f.db.Create(&forged).Error)
	_, e = r.Resolve(careerRepoContext(11, "bob"), "model")
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	require.Error(t, f.db.Exec("DELETE FROM career_model_credentials WHERE subject_id='web_user:alice'").Error)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive',updated_at=clock_timestamp() WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = r.Resolve(ctx, "model")
	require.ErrorIs(t, e, types.ErrCareerForbidden)
}
func TestCareerCredentialsPostgresStrictEncryptionAndMigration(t *testing.T) {
	f := extractionPG(t)
	r := NewCareerCredentialRepository(f.db)
	ctx := careerRepoContext(11, "alice")
	careerRepositoryMigration(t, f.db, "000161_career_private_model_credentials.down.sql")
	careerRepositoryMigration(t, f.db, "000161_career_private_model_credentials.up.sql")
	bad := f.db.Exec("INSERT INTO career_model_credentials(tenant_id,subject_id,model_id,revision,mode,encrypted_key,created_at,updated_at) VALUES(11,'web_user:alice','null-key',1,'personal',NULL,clock_timestamp(),clock_timestamp())").Error
	require.ErrorContains(t, bad, "career_credential_cipher_shape", "a SQL CHECK must reject NULL rather than treating it as unknown")
	t.Setenv("SYSTEM_AES_KEY", "")
	require.False(t, r.EncryptionAvailable())
	_, e := r.Put(ctx, "model", types.CareerCredentialWrite{Mode: "personal", APIKey: syntheticCredentialKey})
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	rows, e := r.List(ctx)
	require.NoError(t, e)
	require.Empty(t, rows)
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	// Encryption-looking input is still encrypted as a new plaintext value.
	_, e = r.Put(ctx, "model", types.CareerCredentialWrite{Mode: "personal", APIKey: "enc:v1:SYNTHETIC-PREFIX"})
	require.NoError(t, e)
	v, e := r.Resolve(ctx, "model")
	require.NoError(t, e)
	require.Equal(t, "enc:v1:SYNTHETIC-PREFIX", v.APIKey)
	t.Setenv("SYSTEM_AES_KEY", "abcdef0123456789abcdef0123456789")
	_, e = r.Resolve(ctx, "model")
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	// Blocking and clearing must work with a lost/rotated encryption key.
	state, e := r.Put(ctx, "model", types.CareerCredentialWrite{ExpectedRevision: 1, Mode: "blocked"})
	require.NoError(t, e)
	require.EqualValues(t, 2, state.Revision)
	var n int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM career_model_credentials WHERE encrypted_key IS NOT NULL").Scan(&n).Error)
	require.Zero(t, n)
	_, e = r.Resolve(ctx, "model")
	require.ErrorIs(t, e, types.ErrCareerCredentialUnavailable)
	raw, e := os.ReadFile("../../../migrations/versioned/000161_career_private_model_credentials.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(raw)).Error }))
	require.True(t, f.db.Migrator().HasColumn("career_model_request_reservations", "credential_revision"))
	for _, bad := range []types.CareerCredentialWrite{{Mode: "personal"}, {Mode: "personal", APIKey: "bad\nkey"}, {Mode: "deployment", APIKey: syntheticCredentialKey}, {Mode: "other"}} {
		_, e = r.Put(ctx, "model", bad)
		require.ErrorIs(t, e, types.ErrCareerCredentialInvalid)
	}
}
func TestCareerCredentialsPostgresRotationStopsInFlightSend(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	f := generationPG(t)
	ctx, in := f.generationCommand(t)
	r := NewCareerCredentialRepository(f.db)
	_, e := r.Put(ctx, in.ModelID, types.CareerCredentialWrite{Mode: "personal", APIKey: syntheticCredentialKey})
	require.NoError(t, e)
	run, e := f.generations.Create(ctx, in)
	require.NoError(t, e)
	lease, e := f.generations.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, in.ModelDigest, in.PayloadDigest, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	var reservation types.CareerModelRequestReservation
	require.NoError(t, f.db.Take(&reservation, "run_id=?", run.ID).Error)
	require.EqualValues(t, 1, reservation.CredentialRevision)
	_, e = r.Put(ctx, in.ModelID, types.CareerCredentialWrite{ExpectedRevision: 1, Mode: "blocked"})
	require.NoError(t, e)
	ok, e = f.generations.ContinueSend(context.Background(), run.ID, lease.Token, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	current, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", current.Status)
	require.True(t, current.DeliveryMayHaveOccurred)
	usage, e := NewCareerPreferencesRepository(f.db).Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, usage.Usage.ReservedRequests)
	_, e = r.Put(ctx, in.ModelID, types.CareerCredentialWrite{ExpectedRevision: 2, Mode: "deployment"})
	require.NoError(t, e)
	value, e := r.Resolve(ctx, in.ModelID)
	require.NoError(t, e)
	require.Equal(t, "deployment", value.Mode)
	require.Empty(t, value.APIKey)
}
func TestCareerCredentialsPostgresConcurrentCAS(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	f := generationPG(t)
	db := structureParallel(t, f.compositionFixture.matchFixture.structureFixture)
	r := NewCareerCredentialRepository(db)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := r.Put(careerRepoContext(11, "alice"), "model", types.CareerCredentialWrite{Mode: "personal", APIKey: syntheticCredentialKey})
			results <- e
		}()
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
			conflict++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, conflict)
}
