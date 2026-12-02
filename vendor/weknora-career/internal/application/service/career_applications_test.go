package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

type applicationRepoDouble struct {
	interfaces.CareerApplicationRepository
	calls  int
	key    string
	fields types.CareerApplicationFields
	item   types.CareerApplicationItemFields
}

func (r *applicationRepoDouble) Create(_ context.Context, f types.CareerApplicationFields, k string) (*types.CareerApplication, error) {
	r.calls++
	r.key = k
	r.fields = f
	return &types.CareerApplication{CareerApplicationFields: f}, nil
}
func (r *applicationRepoDouble) CreateItem(_ context.Context, _ string, f types.CareerApplicationItemFields, k string) (*types.CareerApplicationItem, error) {
	r.calls++
	r.key = k
	r.item = f
	return &types.CareerApplicationItem{CareerApplicationItemFields: f}, nil
}
func TestCareerApplicationServiceValidationAndCanonicalization(t *testing.T) {
	_, ctx, _ := compositionFixture()
	r := &applicationRepoDouble{}
	s := NewCareerApplicationService(r)
	key := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	at := time.Date(2026, 10, 30, 8, 0, 0, 123456789, time.FixedZone("offset", 8*3600))
	f := types.CareerApplicationFields{Company: " 公司 ", Role: "岗位", Stage: "saved", AppliedAt: &at}
	_, err := s.Create(ctx, f, key)
	require.NoError(t, err)
	require.Len(t, r.key, 64)
	require.NotEqual(t, key, r.key)
	require.Equal(t, " 公司 ", r.fields.Company)
	require.Equal(t, time.UTC, r.fields.AppliedAt.Location())
	require.Equal(t, 123456000, r.fields.AppliedAt.Nanosecond())
	for _, bad := range []types.CareerApplicationFields{
		{Company: " ", Role: "role", Stage: "saved"},
		{Company: "x", Role: "role", Stage: "made_up"},
		{Company: "x", Role: "role", Stage: "saved", Notes: "a\x00b"},
		{Company: strings.Repeat("中", 201), Role: "role", Stage: "saved"},
	} {
		_, err = s.Create(ctx, bad, key)
		require.Error(t, err)
	}
	_, err = s.Create(ctx, f, strings.ToUpper(key))
	require.Error(t, err)
	_, err = s.Create(context.Background(), f, key)
	require.Error(t, err)
	require.Equal(t, 1, r.calls)
}
func TestCareerApplicationServiceItemAndScopeGuards(t *testing.T) {
	_, ctx, _ := compositionFixture()
	r := &applicationRepoDouble{}
	s := NewCareerApplicationService(r)
	id, key := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", uuid.NewString()
	todo := types.CareerApplicationItemFields{Kind: "todo", Title: "待办", Todo: &types.CareerTodoFields{Status: "open"}}
	_, err := s.CreateItem(ctx, id, todo, key)
	require.NoError(t, err)
	bad := todo
	bad.Offer = &types.CareerOfferFields{Status: "pending"}
	_, err = s.CreateItem(ctx, id, bad, key)
	require.Error(t, err)
	bad = todo
	bad.Todo = nil
	_, err = s.CreateItem(ctx, id, bad, key)
	require.Error(t, err)
	_, err = s.Update(ctx, id, 0, types.CareerApplicationFields{})
	require.Error(t, err)
	require.Error(t, s.Delete(ctx, id, 0))
	_, err = s.UpdateItem(ctx, id, id, 0, todo)
	require.Error(t, err)
	require.Error(t, s.DeleteItem(ctx, id, id, 0))
	_, _, err = s.List(ctx, "invalid", 20, 0)
	require.Error(t, err)
	_, _, err = s.List(ctx, "", 101, 0)
	require.Error(t, err)
	_, _, err = s.ListItems(ctx, id, 20, 10001)
	require.Error(t, err)
	_, _, err = s.History(ctx, id, 0, 0)
	require.Error(t, err)
	_, err = s.Get(ctx, "bad-id")
	require.Error(t, err)
	_, err = s.GetItem(ctx, id, "bad-id")
	require.Error(t, err)
	require.Equal(t, 1, r.calls)
}
