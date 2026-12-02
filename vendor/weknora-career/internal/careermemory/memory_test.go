package careermemory

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func testID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func fixture() *types.CareerMemorySnapshot {
	now := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	return &types.CareerMemorySnapshot{ID: testID(1), Revision: 1, CareerMemoryContent: types.CareerMemoryContent{Kind: types.MemoryKindProfile, Content: " 我计划寻找 Go 开发工作。\n保留这一行。 "}, Status: types.CareerMemoryPending, Origin: types.CareerMemoryOrigin, SourceRefs: []types.CareerMemorySourceRef{}, CreatedAt: now, UpdatedAt: now}
}
func TestMemoryPreservesExactCareerContent(t *testing.T) {
	for _, kind := range []string{types.MemoryKindProfile, types.MemoryKindPreference, types.MemoryKindFact, types.MemoryKindTask} {
		for _, s := range []string{"  职业目标\n继续学习\tGo  ", "联系手机 13800138000，面试时可使用。", "我学习密码学、Token 鉴权和 OAuth，不要称为已掌握。", "公司业务编号 ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789LONGIDENTIFIER", "我希望隐私保护好自己的经历。"} {
			c := types.CareerMemoryContent{Kind: kind, Content: s}
			original := c
			require.NoError(t, ValidateContent(c))
			require.Equal(t, original, c)
		}
	}
	for _, bad := range []string{"interest", "PROFILE", "unknown", ""} {
		require.ErrorIs(t, ValidateContent(types.CareerMemoryContent{Kind: bad, Content: "职业目标"}), types.ErrCareerMemoryInvalid)
	}
}
func TestMemoryRuneLimitUnicodeNoTruncation(t *testing.T) {
	c := types.CareerMemoryContent{Kind: types.MemoryKindFact, Content: strings.Repeat("😀", 300)}
	require.NoError(t, ValidateContent(c))
	c.Content += "😀"
	before := c.Content
	require.ErrorIs(t, ValidateContent(c), types.ErrCareerMemoryInvalid)
	require.Equal(t, before, c.Content)
	for _, bad := range []string{"", " \n\t ", string([]byte{0xff}), "职业\x00目标", "职业\u202e目标", "职业\u2067目标"} {
		require.ErrorIs(t, ValidateContent(types.CareerMemoryContent{Kind: types.MemoryKindFact, Content: bad}), types.ErrCareerMemoryInvalid)
	}
}
func TestMemoryHighConfidenceCredentialsRejectedWithoutEcho(t *testing.T) {
	for _, secret := range []string{"sk-" + strings.Repeat("z", 20), "ghp_" + strings.Repeat("x", 25), "github_pat_" + strings.Repeat("a", 25), "-----BEGIN PRIVATE KEY-----", "password: synthetic-password", "密钥：synthetic-key", "api_key=synthetic-key"} {
		c := types.CareerMemoryContent{Kind: types.MemoryKindFact, Content: secret}
		e := ValidateContent(c)
		require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
		require.NotContains(t, e.Error(), secret)
		require.Equal(t, secret, c.Content)
	}
}
func sourceCases() []types.CareerMemorySourceRef {
	return []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: testID(2), Revision: 1, RequirementID: testID(3)}, {Kind: "interview_review_dimension", RunID: testID(4), DimensionID: "reasoning"}, {Kind: "roadmap_checkin", RoadmapID: testID(5), Revision: 1, CheckinID: testID(6)}}
}
func TestMemoryTypedSourcesAreNotAuthorityOrObjectiveClaims(t *testing.T) {
	refs := sourceCases()
	require.NoError(t, ValidateSources(refs))
	require.NoError(t, ValidateSources(nil))
	for i := range refs {
		bad := append([]types.CareerMemorySourceRef{}, refs...)
		bad[i].Kind = "objective_skill_proof"
		require.ErrorIs(t, ValidateSources(bad), types.ErrCareerMemoryInvalid)
	}
	for _, bad := range []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: testID(2), Revision: 0, RequirementID: testID(3)}, {Kind: "match_requirement", ReportID: testID(2), Revision: types.CareerMatchMaxRevisions + 1, RequirementID: testID(3)}, {Kind: "match_requirement", ReportID: testID(2), Revision: 1, RequirementID: testID(3), DimensionID: "reasoning"}, {Kind: "interview_review_dimension", RunID: testID(4), DimensionID: "made_up"}, {Kind: "interview_review_dimension", RunID: testID(4), DimensionID: "reasoning", Revision: 1}, {Kind: "roadmap_checkin", RoadmapID: testID(5), Revision: types.CareerRoadmapMaxRevisions + 1, CheckinID: testID(6)}, {Kind: "roadmap_checkin", RoadmapID: testID(5), Revision: 1, CheckinID: testID(6), RunID: testID(4)}} {
		require.ErrorIs(t, ValidateSources([]types.CareerMemorySourceRef{bad}), types.ErrCareerMemoryInvalid)
	}
	require.ErrorIs(t, ValidateSources(append(refs, refs[0])), types.ErrCareerMemoryInvalid)
	many := []types.CareerMemorySourceRef{}
	for n := 0; n < 6; n++ {
		many = append(many, types.CareerMemorySourceRef{Kind: "roadmap_checkin", RoadmapID: testID(n + 10), Revision: 1, CheckinID: testID(n + 20)})
	}
	require.ErrorIs(t, ValidateSources(many), types.ErrCareerMemoryLimit)
	bad := refs[0]
	bad.ReportID = "ABCDEFAB-0000-4000-8000-000000000001"
	require.ErrorIs(t, ValidateSources([]types.CareerMemorySourceRef{bad}), types.ErrCareerMemoryInvalid)
}
func TestMemoryConfirmEditRequiresNewCurrentConsent(t *testing.T) {
	s := fixture()
	s.SourceRefs = sourceCases()
	before, _ := json.Marshal(s)
	require.NoError(t, ValidateSnapshot(s))
	now := s.UpdatedAt.Add(time.Minute)
	confirmed, e := Confirm(s, 1, true, now)
	require.NoError(t, e)
	require.EqualValues(t, 2, confirmed.Revision)
	require.EqualValues(t, 2, *confirmed.ConfirmedRevision)
	require.Equal(t, types.CareerMemoryConfirmed, confirmed.Status)
	_, e = Confirm(confirmed, 2, true, now.Add(time.Minute))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	content := confirmed.CareerMemoryContent
	content.Content = "用户修改后的候选"
	edited, e := Edit(confirmed, content, 2, now.Add(time.Minute))
	require.NoError(t, e)
	require.EqualValues(t, 3, edited.Revision)
	require.Equal(t, types.CareerMemoryPending, edited.Status)
	require.Nil(t, edited.ConfirmedRevision)
	require.Equal(t, confirmed.SourceRefs, edited.SourceRefs)
	_, e = Confirm(edited, 2, true, now.Add(2*time.Minute))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	current, e := Confirm(edited, 3, true, now.Add(2*time.Minute))
	require.NoError(t, e)
	require.EqualValues(t, 4, *current.ConfirmedRevision)
	after, _ := json.Marshal(s)
	require.Equal(t, string(before), string(after))
	require.Equal(t, types.CareerMemoryConfirmed, confirmed.Status, "old history stays intact, not current authority")
	edited.SourceRefs[0].ReportID = testID(99)
	require.NotEqual(t, edited.SourceRefs, confirmed.SourceRefs, "owned source slice")
}
func TestMemorySameTextEditStillPendingAndExactFormsNotDeduplicated(t *testing.T) {
	s := fixture()
	now := s.UpdatedAt.Add(time.Minute)
	confirmed, e := Confirm(s, 1, true, now)
	require.NoError(t, e)
	edited, e := Edit(confirmed, confirmed.CareerMemoryContent, 2, now.Add(time.Minute))
	require.NoError(t, e)
	require.Equal(t, types.CareerMemoryPending, edited.Status)
	require.Nil(t, edited.ConfirmedRevision)
	for _, value := range []string{"Go", " Go ", "Ｇｏ", "go"} {
		c := types.CareerMemoryContent{Kind: types.MemoryKindFact, Content: value}
		require.NoError(t, ValidateContent(c))
		require.Equal(t, value, c.Content)
	}
}
func TestMemorySnapshotRejectsForgedConfirmationAndStates(t *testing.T) {
	for _, mutate := range []func(*types.CareerMemorySnapshot){func(s *types.CareerMemorySnapshot) { v := int64(1); s.ConfirmedRevision = &v }, func(s *types.CareerMemorySnapshot) { s.Status = "active" }, func(s *types.CareerMemorySnapshot) { s.Status = types.CareerMemoryConfirmed }, func(s *types.CareerMemorySnapshot) {
		s.Status = types.CareerMemoryConfirmed
		v := int64(1)
		s.ConfirmedRevision = &v
	}, func(s *types.CareerMemorySnapshot) { s.Origin = "auto_extracted" }, func(s *types.CareerMemorySnapshot) { s.UpdatedAt = s.CreatedAt.Add(-time.Second) }} {
		s := fixture()
		mutate(s)
		require.ErrorIs(t, ValidateSnapshot(s), types.ErrCareerMemoryInvalid)
	}
	s := fixture()
	_, e := Confirm(s, 1, false, s.UpdatedAt.Add(time.Minute))
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	_, e = Edit(s, s.CareerMemoryContent, 2, s.UpdatedAt.Add(time.Minute))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	s.Revision = types.CareerMemoryMaxRevisions
	_, e = Confirm(s, s.Revision, true, s.UpdatedAt.Add(time.Minute))
	require.ErrorIs(t, e, types.ErrCareerMemoryLimit)
}
func TestMemoryEscapedBudgetsRejectNoPartialSuccess(t *testing.T) {
	require.ErrorIs(t, budget(strings.Repeat("<", 3000), types.CareerMemoryMaxRequestBytes), types.ErrCareerMemoryLimit)
	c := types.CareerMemoryContent{Kind: types.MemoryKindFact, Content: strings.Repeat("<", 300)}
	require.NoError(t, ValidateCandidate(c, sourceCases()))
	require.ErrorIs(t, budget(strings.Repeat("<", 12000), types.CareerMemoryMaxSnapshotBytes), types.ErrCareerMemoryLimit)
}
