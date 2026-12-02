package careerstructure

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestResumeDiagnosisWholeSourceAndExactUnicodeAnchors(t *testing.T) {
	text := "合成人物😀é\r\n## 教育背景\r\n\r\n## 项目经历\r\n- 2024 负责相关工作\r\n## 技能\r\n- Go\r\nTBD"
	basis := basisFor(text, "resume")
	blocks := []types.SourceBlock{{Start: 0, End: len([]rune(text)), Locator: types.SourceLocator{Type: "pdf", Page: 2, Partial: true, SourceHash: basis.SourceSHA256, Quote: "not authority"}}}
	report, e := Diagnose(basis, text, blocks, nil)
	require.NoError(t, e)
	require.Equal(t, len([]rune(text)), report.ScannedRunes)
	require.Nil(t, report.Review)
	require.False(t, report.Truncated)
	require.Equal(t, "heading_only", report.Sections[0].State)
	require.Equal(t, "identified", report.Sections[1].State)
	require.Equal(t, "identified", report.Sections[2].State)
	codes := map[string]bool{}
	for _, f := range report.Findings {
		codes[f.Code] = true
		for _, ev := range f.Evidence {
			require.Equal(t, string([]rune(text)[ev.Start:ev.End]), ev.Quote)
			require.Equal(t, SHA256(ev.Quote), ev.QuoteSHA256)
			require.Equal(t, "partial", ev.Coverage)
			require.Equal(t, 2, ev.Locators[0].Page)
			require.Empty(t, ev.Locators[0].Quote)
		}
	}
	require.True(t, codes["placeholder_marker"])
	require.True(t, codes["vague_responsibility"])
	require.False(t, codes["year_marker_not_found"])
	again, e := Diagnose(basis, text, blocks, nil)
	require.NoError(t, e)
	require.Equal(t, report, again)
}

func TestResumeDiagnosisSourceOnlyBeyondCandidateAndFindingCaps(t *testing.T) {
	text := strings.Repeat("- TBD\n\n", 300)
	basis := basisFor(text, "resume")
	_, e := Generate(basis, text, nil)
	require.ErrorIs(t, e, ErrLimit)
	report, e := Diagnose(basis, text, nil, nil)
	require.NoError(t, e)
	require.Len(t, report.Findings, 100)
	require.Equal(t, 304, report.FindingCount)
	require.True(t, report.Truncated)
	require.Equal(t, len([]rune(text)), report.ScannedRunes)
	seen := map[string]bool{}
	for _, f := range report.Findings {
		require.False(t, seen[f.ID])
		seen[f.ID] = true
	}
}

func TestResumeDiagnosisRehydratesEvidenceAndBindsSavedReview(t *testing.T) {
	text := "技能\nGo"
	basis := basisFor(text, "resume")
	generated, e := Generate(basis, text, nil)
	require.NoError(t, e)
	claim := generated.Claims[0]
	claim.Value = "人工补充，尚待自己核实"
	claim.Status = "confirmed"
	claim.Evidence[0].Quote = "corrupted stored quote"
	saved := &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: basis, Claims: []types.CareerStructureClaim{claim}}
	before, _ := json.Marshal(saved)
	report, e := Diagnose(basis, text, nil, saved)
	require.NoError(t, e)
	require.Equal(t, 1, report.ConfirmedCount)
	require.Equal(t, saved.ID, report.Review.StructureID)
	found := false
	for _, f := range report.Findings {
		if f.Code == "claim_needs_source_review" {
			found = true
			require.Equal(t, claim.ID, *f.ClaimID)
			require.Equal(t, "Go", f.Evidence[0].Quote)
		}
	}
	require.True(t, found)
	after, _ := json.Marshal(saved)
	require.Equal(t, before, after)
	saved.Basis.VersionID = uuid.NewString()
	_, e = Diagnose(basis, text, nil, saved)
	require.ErrorIs(t, e, ErrInvalidBasis)
	_, e = Diagnose(basisFor(text, "job"), text, nil, nil)
	require.ErrorIs(t, e, ErrInvalidBasis)
	bad := basis
	bad.TextSHA256 = strings.Repeat("f", 64)
	_, e = Diagnose(bad, text, nil, nil)
	require.ErrorIs(t, e, ErrInvalidBasis)
}

func TestResumeDiagnosisBoundsOverlappingNativeLocations(t *testing.T) {
	text := "TODO"
	basis := basisFor(text, "resume")
	blocks := make([]types.SourceBlock, 10000)
	for i := range blocks {
		blocks[i] = types.SourceBlock{Start: 0, End: 4, Locator: types.SourceLocator{Type: "pdf", Page: i + 1, SourceHash: basis.SourceSHA256}}
	}
	report, e := Diagnose(basis, text, blocks, nil)
	require.ErrorIs(t, e, ErrLimit)
	require.Nil(t, report)
}
