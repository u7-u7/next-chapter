package careermatchreview

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func fixture() *types.CareerMatchSources {
	mk := func(kind string) *types.CareerStructure {
		return &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: types.CareerStructureBasis{DocumentKind: kind, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}}
	}
	r, j := mk(types.CareerResume), mk(types.CareerJob)
	r.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), Kind: "skill", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "project", Status: "proposed"}}
	j.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), Kind: "jd_requirement", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "jd_requirement", Status: "confirmed"}, {ID: uuid.NewString(), Kind: "jd_requirement", Status: "proposed"}, {ID: uuid.NewString(), Kind: "jd_requirement", Status: "rejected"}, {ID: uuid.NewString(), Kind: "other", Status: "confirmed"}}
	return &types.CareerMatchSources{Resume: r, Job: j, ResumeCurrentRevision: 3, JobCurrentRevision: 2}
}
func TestCareerMatchReviewUnknownSelectionAndWeights(t *testing.T) {
	s := fixture()
	v, err := Build(s, nil, true)
	require.NoError(t, err)
	require.Nil(t, v.Totals.ScoreBasisPoints)
	require.Equal(t, 10000, v.Totals.UpperBasisPoints)
	require.Equal(t, 3, v.Selection.ExcludedCount)
	require.Equal(t, 1, v.Selection.PendingCount)
	require.Equal(t, 1, v.Selection.RejectedCount)
	require.Equal(t, 1, v.Selection.ConfirmedOtherCount)
	in := Inputs(v)
	in[0].Status = "partial"
	in[0].Weight = 3
	in[0].Reason = "仅有基础项目，仍缺生产验证"
	in[0].EvidenceClaimIDs = []string{s.Resume.Claims[0].ID}
	in[1].Weight = 2
	v, err = Build(s, in, false)
	require.NoError(t, err)
	require.Equal(t, 3, v.Totals.EarnedHalfUnits)
	require.Equal(t, 10, v.Totals.PossibleHalfUnits)
	require.Equal(t, 3000, v.Totals.LowerBasisPoints)
	require.Equal(t, 7000, v.Totals.UpperBasisPoints)
	require.Equal(t, 6000, v.Totals.AssessedBasisPoints)
	state := State(s)
	require.True(t, state.ResumeChanged)
	require.False(t, state.JobChanged)
	in[1].Status = "gap"
	in[1].Reason = "本人明确确认缺少该技能"
	v, err = Build(s, in, false)
	require.NoError(t, err)
	require.Equal(t, 3000, *v.Totals.ScoreBasisPoints)
	require.Zero(t, v.Totals.UnknownWeight)
}
func TestCareerMatchReviewRejectsInvalidSnapshotsAndDecisions(t *testing.T) {
	for _, mode := range []string{"missing-source", "wrong-kind", "schema", "duplicate-resume", "duplicate-job", "no-confirmed-resume", "no-requirements", "wrong-snapshot-evidence", "duplicate-evidence", "blank-reason", "invalid-weight", "oversized-reason", "invalid-control", "incomplete", "duplicate-requirement"} {
		t.Run(mode, func(t *testing.T) {
			s := fixture()
			v, err := Build(s, nil, true)
			require.NoError(t, err)
			in := Inputs(v)
			in[0].Status = "supported"
			in[0].Reason = "依据"
			in[0].EvidenceClaimIDs = []string{s.Resume.Claims[0].ID}
			switch mode {
			case "missing-source":
				s.Resume = nil
			case "wrong-kind":
				s.Resume.Basis.DocumentKind = types.CareerJob
			case "schema":
				s.Job.Basis.SchemaVersion = "invalid"
			case "duplicate-resume":
				s.Resume.Claims = append(s.Resume.Claims, s.Resume.Claims[0])
			case "duplicate-job":
				s.Job.Claims = append(s.Job.Claims, s.Job.Claims[0])
			case "no-confirmed-resume":
				s.Resume.Claims[0].Status = "rejected"
			case "no-requirements":
				s.Job.Claims[0].Status = "rejected"
				s.Job.Claims[1].Status = "rejected"
			case "wrong-snapshot-evidence":
				in[0].EvidenceClaimIDs = []string{s.Resume.Claims[1].ID}
			case "duplicate-evidence":
				in[0].EvidenceClaimIDs = append(in[0].EvidenceClaimIDs, in[0].EvidenceClaimIDs[0])
			case "blank-reason":
				in[0].Reason = " "
			case "invalid-weight":
				in[0].Weight = 6
			case "oversized-reason":
				in[0].Reason = strings.Repeat("中", 2001)
			case "invalid-control":
				in[0].Reason = "x\x00"
			case "incomplete":
				in = in[:1]
			case "duplicate-requirement":
				in[1] = in[0]
			}
			_, err = Build(s, in, false)
			require.Error(t, err)
		})
	}
}
