package service

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

type privateLookupRepo struct {
	interfaces.ModelRepository
	model  *types.Model
	err    error
	calls  int
	tenant uint64
	id     string
}

func (r *privateLookupRepo) GetByID(_ context.Context, tenant uint64, id string) (*types.Model, error) {
	r.calls++
	r.tenant = tenant
	r.id = id
	return r.model, r.err
}

func TestCareerPrivateModelLookupSuppressesLogsPreservesResults(t *testing.T) {
	// Logger output is process-global: no parallel tests while capturing it.
	log := logger.GetLogger(context.Background()).Logger
	oldOut, oldLevel := log.Out, log.GetLevel()
	var out bytes.Buffer
	log.SetOutput(&out)
	log.SetLevel(logrus.DebugLevel)
	defer func() { log.SetOutput(oldOut); log.SetLevel(oldLevel) }()
	repoErr := errors.New("PRIVATE_REPOSITORY_ERROR_SENTINEL")
	for _, tc := range []struct {
		name           string
		status         types.ModelStatus
		err            error
		missing, empty bool
	}{
		{name: "active", status: types.ModelStatusActive},
		{name: "downloading", status: types.ModelStatusDownloading},
		{name: "download_failed", status: types.ModelStatusDownloadFailed},
		{name: "abnormal", status: types.ModelStatus("PRIVATE_STATUS_SENTINEL")},
		{name: "repository_error", err: repoErr},
		{name: "missing", missing: true},
		{name: "empty_id", empty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &types.Model{ID: "PRIVATE_MODEL_ID_SENTINEL", Name: "PRIVATE_MODEL_NAME_SENTINEL", Status: tc.status}
			if tc.missing {
				model = nil
			}
			id := "PRIVATE_MODEL_ID_SENTINEL"
			if tc.empty {
				id = ""
			}
			base := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(917))
			var ordinaryError error
			for _, private := range []bool{false, true} {
				out.Reset()
				r := &privateLookupRepo{model: model, err: tc.err}
				s := &modelService{repo: r}
				ctx := base
				if private {
					ctx = api.WithPrivateModelCall(ctx)
				}
				got, err := s.GetModelByID(ctx, id)
				if !private {
					ordinaryError = err
					require.NotEmpty(t, out.String(), "ordinary positive control")
				} else {
					require.Empty(t, out.String(), "private lookup must produce no log output")
				}
				if tc.err != nil {
					require.ErrorIs(t, err, tc.err)
				} else if tc.missing {
					require.ErrorIs(t, err, ErrModelNotFound)
				} else if !tc.empty && tc.status == types.ModelStatusActive {
					require.NoError(t, err)
					require.Same(t, model, got)
				} else {
					require.Error(t, err)
					require.Nil(t, got)
				}
				if private && ordinaryError != nil {
					require.Equal(t, ordinaryError.Error(), err.Error())
				}
				if tc.empty {
					require.Zero(t, r.calls)
				} else {
					require.Equal(t, 1, r.calls)
					require.Equal(t, uint64(917), r.tenant)
					require.Equal(t, id, r.id)
				}
				if !private && !tc.empty && !tc.missing && tc.err == nil {
					require.Contains(t, out.String(), "PRIVATE_MODEL_NAME_SENTINEL")
				}
				if !private && tc.err != nil {
					require.Contains(t, out.String(), repoErr.Error())
					require.Contains(t, out.String(), "PRIVATE_MODEL_ID_SENTINEL")
				}
			}
		})
	}
}
