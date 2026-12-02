package repository

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestCareerGenerationPostgresContinueSendFencing(t *testing.T) {
	f := generationPG(t)
	owner, c := f.generationCommand(t)
	run, e := f.generations.Create(owner, c)
	require.NoError(t, e)
	worker := context.Background()
	lease, e := f.generations.Claim(worker, run.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	ok, e := f.generations.ContinueSend(worker, run.ID, lease.Token, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	ok, e = f.generations.ConsumeSend(worker, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = f.generations.ContinueSend(worker, run.ID, "wrong", c.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	ok, e = f.generations.ContinueSend(worker, run.ID, lease.Token, c.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	_, e = f.generations.Cancel(owner, run.ID, c.Now.Add(4*time.Second))
	require.NoError(t, e)
	ok, e = f.generations.ContinueSend(worker, run.ID, lease.Token, c.Now.Add(5*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	_, e = f.generations.ContinueSend(owner, run.ID, lease.Token, c.Now.Add(5*time.Second))
	require.Error(t, e, "worker method rejects user-bearing contexts")
}
