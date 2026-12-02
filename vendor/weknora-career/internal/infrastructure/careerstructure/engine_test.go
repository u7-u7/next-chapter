package careerstructure

import (
	"math"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func basisFor(text, kind string) types.CareerStructureBasis {
	b := types.CareerStructureBasis{DocumentID: "10000000-0000-4000-8000-000000000001", VersionID: "20000000-0000-4000-8000-000000000001", DocumentKind: kind, SourceSHA256: strings.Repeat("a", 64), TextSHA256: SHA256(text), SourceProvenance: "extracted_resume", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}
	run, parser := "30000000-0000-4000-8000-000000000001", "career-private-docreader/v2"
	b.ExtractionRunID = &run
	b.ParserVersion = &parser
	if kind == "job" {
		b.ExtractionRunID = nil
		b.ParserVersion = nil
		b.SourceProvenance = "provided_job_text"
		b.SourceSHA256 = b.TextSHA256
	}
	return b
}
func input(value string, ranges ...types.CareerStructureEvidenceInput) types.CareerStructureClaimInput {
	return types.CareerStructureClaimInput{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "skill", Field: "statement", Value: value, Status: "proposed", Evidence: ranges}
}
func claimInput(c types.CareerStructureClaim) types.CareerStructureClaimInput {
	i := types.CareerStructureClaimInput{ID: c.ID, GroupID: c.GroupID, Kind: c.Kind, Field: c.Field, Value: c.Value, Status: c.Status, Evidence: []types.CareerStructureEvidenceInput{}}
	for _, e := range c.Evidence {
		i.Evidence = append(i.Evidence, types.CareerStructureEvidenceInput{Start: e.Start, End: e.End})
	}
	return i
}
func TestGenerateChineseEmojiCRLFAndExplicitLabels(t *testing.T) {
	text := "# 教育背景\r\n学校: 合成大学😀\r\n学历：本科\r\n\r\n## 项目经历\r\n- 项目名称：校园工具\r\n  描述：支持 A 或 B，不宣称收益。\r\n\r\n## 技能\r\n- Go, Java or Python（不要求全部）\r\n"
	b := basisFor(text, "resume")
	before := text
	r, err := Generate(b, text, nil)
	require.NoError(t, err)
	require.Len(t, r.Claims, 5)
	require.Equal(t, before, text)
	require.Equal(t, "institution", r.Claims[0].Field)
	require.Equal(t, "合成大学😀", r.Claims[0].Value)
	require.Equal(t, r.Claims[0].GroupID, r.Claims[1].GroupID)
	require.Equal(t, "name", r.Claims[2].Field)
	require.Equal(t, "project", r.Claims[3].Kind)
	require.Equal(t, "Go, Java or Python（不要求全部）", r.Claims[4].Value)
	for _, c := range r.Claims {
		require.Equal(t, "proposed", c.Status)
		require.Equal(t, "source_literal", c.Origin)
		require.Equal(t, "support", c.EvidenceUse)
		require.Equal(t, "unknown", c.Evidence[0].Coverage)
		require.Equal(t, c.Value, string([]rune(text)[c.Evidence[0].Start:c.Evidence[0].End]))
		require.Equal(t, SHA256(c.Value), c.Evidence[0].QuoteSHA256)
	}
	again, err := Generate(b, text, nil)
	require.NoError(t, err)
	require.Equal(t, r, again)
}
func TestGenerateDoesNotInferFactsOrSplitAlternatives(t *testing.T) {
	text := "任职要求\n- Java or Python；不要求两者都熟悉\n- 无需五年工作经验\n## Benefits\n- 免费午餐\n"
	r, err := Generate(basisFor(text, "job"), text, nil)
	require.NoError(t, err)
	require.Len(t, r.Claims, 4)
	require.Equal(t, "Java or Python；不要求两者都熟悉", r.Claims[0].Value)
	require.Equal(t, "requirement", r.Claims[0].Field)
	require.Equal(t, "无需五年工作经验", r.Claims[1].Value)
	// Unknown headings remain source text, rather than invented requirements.
	require.Equal(t, "unclassified", r.Claims[2].Kind)
}
func TestGenerateUnknownTextAndMissingLabelsAreNotInvented(t *testing.T) {
	text := "2024 Foo 99%\n学校：\n姓名：合成人物\n"
	r, err := Generate(basisFor(text, "resume"), text, nil)
	require.NoError(t, err)
	require.Len(t, r.Claims, 2)
	require.Equal(t, "unclassified", r.Claims[0].Kind)
	require.Equal(t, "2024 Foo 99%", r.Claims[0].Value)
	require.Contains(t, r.Diagnostics, types.CareerStructureDiagnostic{Code: "missing_recognized_section", Message: "未发现已分类的条目；请查看原文并手动分类，这不代表源文件缺少相关经历。"})
}
func TestExactQuotesNeverUseCleanedLocatorQuotes(t *testing.T) {
	text := "**Go**  &amp; 😀\r\nGo\nGo"
	b := basisFor(text, "resume")
	n := len([]rune(text))
	blocks := []types.SourceBlock{{Start: 0, End: n, Locator: types.SourceLocator{Type: "pdf", Page: 1, SourceHash: b.SourceSHA256, Quote: "fabricated", Title: "unsafe", Mapping: "verified", SourceID: "leak"}}}
	r, err := Review(nil, []types.CareerStructureClaimInput{input(text, types.CareerStructureEvidenceInput{Start: 0, End: n})}, b, text, blocks)
	require.NoError(t, err)
	e := r.Claims[0].Evidence[0]
	require.Equal(t, text, e.Quote)
	require.Equal(t, SHA256(text), e.QuoteSHA256)
	require.Equal(t, "full", e.Coverage)
	require.Len(t, e.Locators, 1)
	require.Empty(t, e.Locators[0].Quote)
	require.Empty(t, e.Locators[0].Title)
	require.Empty(t, e.Locators[0].Mapping)
	require.Empty(t, e.Locators[0].SourceID)
	inputs := []types.CareerStructureClaimInput{input("Go", types.CareerStructureEvidenceInput{Start: n - 2, End: n})}
	r, err = Review(nil, inputs, b, text, blocks)
	require.NoError(t, err)
	require.Equal(t, n-2, r.Claims[0].Evidence[0].Start)
}
func TestEvidenceCoverageHonorsGapsUnionAndNativePartial(t *testing.T) {
	text := "ab cd"
	b := basisFor(text, "resume")
	in := []types.CareerStructureClaimInput{input(text, types.CareerStructureEvidenceInput{Start: 0, End: 5})}
	block := func(a, z int, partial bool) types.SourceBlock {
		return types.SourceBlock{Start: a, End: z, Locator: types.SourceLocator{Type: "docx", Block: 1, Partial: partial}}
	}
	for _, tc := range []struct {
		name, want string
		blocks     []types.SourceBlock
	}{{"absent", "unknown", nil}, {"gap whitespace", "partial", []types.SourceBlock{block(0, 2, false), block(3, 5, false)}}, {"overlap union", "full", []types.SourceBlock{block(2, 5, false), block(0, 3, false)}}, {"native partial", "partial", []types.SourceBlock{block(0, 5, true)}}} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := Review(nil, in, b, text, tc.blocks)
			require.NoError(t, e)
			require.Equal(t, tc.want, r.Claims[0].Evidence[0].Coverage)
		})
	}
}
func TestReviewManualAndSelectedLiteralProvenance(t *testing.T) {
	text := "Go\nPython"
	b := basisFor(text, "resume")
	inputs := []types.CareerStructureClaimInput{input("Go", types.CareerStructureEvidenceInput{Start: 0, End: 2}), input("熟练 Go", types.CareerStructureEvidenceInput{Start: 0, End: 2}), input("自述"), input("GoPython", types.CareerStructureEvidenceInput{Start: 0, End: 2}, types.CareerStructureEvidenceInput{Start: 3, End: 9})}
	r, err := Review(nil, inputs, b, text, nil)
	require.NoError(t, err)
	require.Equal(t, "source_literal", r.Claims[0].Origin)
	require.Nil(t, r.Claims[0].RuleID)
	require.Equal(t, "context", r.Claims[1].EvidenceUse)
	require.Equal(t, "manual", r.Claims[1].Origin)
	require.Equal(t, "none", r.Claims[2].EvidenceUse)
	require.Equal(t, "manual", r.Claims[3].Origin)
}
func TestRuleAttributionOnlySurvivesUnchangedLiteral(t *testing.T) {
	text := "技能\n- Go\n- Python"
	b := basisFor(text, "resume")
	g, err := Generate(b, text, nil)
	require.NoError(t, err)
	old := g.Claims[0]
	same := claimInput(old)
	same.Status = "confirmed"
	r, e := Review(g.Claims, []types.CareerStructureClaimInput{same}, b, text, nil)
	require.NoError(t, e)
	require.Equal(t, old.RuleID, r.Claims[0].RuleID)
	changes := []struct {
		name string
		edit func(*types.CareerStructureClaimInput)
	}{
		{"id", func(i *types.CareerStructureClaimInput) { i.ID = uuid.NewString() }}, {"group", func(i *types.CareerStructureClaimInput) { i.GroupID = uuid.NewString() }}, {"kind", func(i *types.CareerStructureClaimInput) { i.Kind = "unclassified" }}, {"field", func(i *types.CareerStructureClaimInput) { i.Field = "description" }}, {"value", func(i *types.CareerStructureClaimInput) { i.Value = "自述" }}, {"new literal", func(i *types.CareerStructureClaimInput) {
			i.Value = "Python"
			i.Evidence = []types.CareerStructureEvidenceInput{{Start: 10, End: 16}}
		}},
	}
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			in := claimInput(old)
			tc.edit(&in)
			r, e := Review(g.Claims, []types.CareerStructureClaimInput{in}, b, text, nil)
			require.NoError(t, e)
			require.Nil(t, r.Claims[0].RuleID)
		})
	}
}
func TestReviewRejectsInvalidInputs(t *testing.T) {
	text := "Go😀"
	b := basisFor(text, "resume")
	for _, tc := range []struct {
		name string
		edit func(*types.CareerStructureClaimInput)
	}{
		{"negative", func(i *types.CareerStructureClaimInput) { i.Evidence[0].Start = -1 }}, {"overflow", func(i *types.CareerStructureClaimInput) { i.Evidence[0].End = math.MaxInt }}, {"utf16", func(i *types.CareerStructureClaimInput) { i.Evidence[0].End = 4 }}, {"empty range", func(i *types.CareerStructureClaimInput) { i.Evidence[0].End = 0 }}, {"unknown field", func(i *types.CareerStructureClaimInput) { i.Field = "salary" }}, {"mismatch field", func(i *types.CareerStructureClaimInput) { i.Kind = "education"; i.Field = "skill_name" }}, {"unknown kind", func(i *types.CareerStructureClaimInput) { i.Kind = "admin" }}, {"unknown status", func(i *types.CareerStructureClaimInput) { i.Status = "approved" }}, {"noncanonical id", func(i *types.CareerStructureClaimInput) { i.ID = "urn:uuid:" + i.ID }}, {"nil id", func(i *types.CareerStructureClaimInput) { i.ID = uuid.Nil.String() }}, {"blank", func(i *types.CareerStructureClaimInput) { i.Value = " \r\n" }}, {"invalid utf8", func(i *types.CareerStructureClaimInput) { i.Value = string([]byte{0xff}) }}, {"nul", func(i *types.CareerStructureClaimInput) { i.Value = "secret\x00" }}, {"duplicate range", func(i *types.CareerStructureClaimInput) { i.Evidence = append(i.Evidence, i.Evidence[0]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := input(text, types.CareerStructureEvidenceInput{Start: 0, End: 3})
			tc.edit(&in)
			r, e := Review(nil, []types.CareerStructureClaimInput{in}, b, text, nil)
			require.Nil(t, r)
			require.ErrorIs(t, e, ErrInvalidInput)
			require.NotContains(t, e.Error(), text)
		})
	}
	a := input(text)
	_, e := Review(nil, []types.CareerStructureClaimInput{a, a}, b, text, nil)
	require.ErrorIs(t, e, ErrInvalidInput)
	c := input(text)
	c.GroupID = a.GroupID
	c.Kind = "education"
	_, e = Review(nil, []types.CareerStructureClaimInput{a, c}, b, text, nil)
	require.ErrorIs(t, e, ErrInvalidInput)
}
func TestBasisAndLocationsFailClosed(t *testing.T) {
	text := "Go"
	b := basisFor(text, "resume")
	for _, tc := range []struct {
		name string
		edit func(*types.CareerStructureBasis)
	}{{"text hash", func(b *types.CareerStructureBasis) { b.TextSHA256 = strings.Repeat("0", 64) }}, {"source hash", func(b *types.CareerStructureBasis) { b.SourceSHA256 = "no" }}, {"run missing", func(b *types.CareerStructureBasis) { b.ExtractionRunID = nil }}, {"wrong provenance", func(b *types.CareerStructureBasis) { b.SourceProvenance = "provided_job_text" }}, {"rules version", func(b *types.CareerStructureBasis) { b.RulesetVersion = "future" }}} {
		t.Run(tc.name, func(t *testing.T) {
			c := b
			tc.edit(&c)
			_, e := Generate(c, text, nil)
			require.ErrorIs(t, e, ErrInvalidBasis)
		})
	}
	for _, loc := range []types.SourceLocator{{Type: "pdf", Page: 0}, {Type: "pdf", Page: 1, BBox: []float64{0, 0, math.NaN(), 1}}, {Type: "docx", Block: 0}, {Type: "pdf", Page: 1, SourceHash: strings.Repeat("b", 64)}, {Type: "text", Start: 0, End: 2}, {Type: "sheet"}} {
		_, e := Generate(b, text, []types.SourceBlock{{Start: 0, End: 2, Locator: loc}})
		require.ErrorIs(t, e, ErrInvalidBasis)
	}
	_, e := Generate(b, text, []types.SourceBlock{{Start: -1, End: 2, Locator: types.SourceLocator{Type: "pdf", Page: 1}}})
	require.ErrorIs(t, e, ErrInvalidBasis)
	invalid := string([]byte{0xff})
	_, e = Generate(basisFor(invalid, "resume"), invalid, nil)
	require.ErrorIs(t, e, ErrInvalidBasis)
}
func TestJobTextHasExactTextLocationsAndNoFabricatedPages(t *testing.T) {
	text := "任职要求\r\n- 不要求 Go 或 Python 全会😀\r\n"
	r, e := Generate(basisFor(text, "job"), text, nil)
	require.NoError(t, e)
	require.Len(t, r.Claims, 1)
	ev := r.Claims[0].Evidence[0]
	require.Equal(t, "full", ev.Coverage)
	require.Len(t, ev.Locators, 1)
	require.Equal(t, "text", ev.Locators[0].Type)
	require.Zero(t, ev.Locators[0].Page)
	require.Equal(t, ev.Start, ev.Locators[0].Start)
	require.Equal(t, ev.End, ev.Locators[0].End)
	b := basisFor(text, "job")
	b.SourceSHA256 = strings.Repeat("a", 64)
	_, e = Generate(b, text, nil)
	require.ErrorIs(t, e, ErrInvalidBasis)
}
func TestResourceLimitsNeverSilentlyTruncate(t *testing.T) {
	for _, text := range []string{strings.Repeat("字", 4001), strings.Repeat("- 行\n", 201), strings.Repeat("a", maxTextBytes+1)} {
		r, e := Generate(basisFor(text, "resume"), text, nil)
		require.Nil(t, r)
		require.ErrorIs(t, e, ErrLimit)
	}
	text := strings.Repeat("字", 4000)
	b := basisFor(text, "resume")
	claims := make([]types.CareerStructureClaimInput, 201)
	for i := range claims {
		claims[i] = input("x")
	}
	_, e := Review(nil, claims, b, text, nil)
	require.ErrorIs(t, e, ErrLimit)
	over := input(strings.Repeat("x", 4001))
	_, e = Review(nil, []types.CareerStructureClaimInput{over}, b, text, nil)
	require.ErrorIs(t, e, ErrLimit)
	six := input("x")
	for i := 0; i < 6; i++ {
		six.Evidence = append(six.Evidence, types.CareerStructureEvidenceInput{Start: i, End: i + 1})
	}
	_, e = Review(nil, []types.CareerStructureClaimInput{six}, b, text, nil)
	require.ErrorIs(t, e, ErrLimit)
	// All individual fields are legal but the serialized result exceeds 1 MiB.
	claims = claims[:100]
	for i := range claims {
		claims[i] = input(text, types.CareerStructureEvidenceInput{Start: 0, End: 4000})
	}
	r, e := Review(nil, claims, b, text, nil)
	require.Nil(t, r)
	require.ErrorIs(t, e, ErrLimit)
}
func TestReviewDoesNotMutateInputOrPriorAndAcceptsRealReplacementRune(t *testing.T) {
	text := "技能\nGo �"
	b := basisFor(text, "resume")
	g, e := Generate(b, text, nil)
	require.NoError(t, e)
	oldValue := g.Claims[0].Value
	in := claimInput(g.Claims[0])
	in.Status = "rejected"
	r, e := Review(g.Claims, []types.CareerStructureClaimInput{in}, b, text, nil)
	require.NoError(t, e)
	r.Claims[0].Evidence[0].Quote = "changed"
	*r.Claims[0].RuleID = "changed"
	require.Equal(t, oldValue, g.Claims[0].Value)
	require.Equal(t, "section_literal", *g.Claims[0].RuleID)
	require.Equal(t, oldValue, g.Claims[0].Evidence[0].Quote)
	require.Equal(t, "proposed", g.Claims[0].Status)
}

func TestWrappedAlternativesAndNegationStayOneExactClaim(t *testing.T) {
	for _, text := range []string{"Requirements\nJava or\nPython", "Requirements\n- Experience is not\n  required", "任职要求\n不要求\n熟悉 Java 与 Python 两者"} {
		r, e := Generate(basisFor(text, "job"), text, nil)
		require.NoError(t, e)
		require.Len(t, r.Claims, 1)
		require.Contains(t, r.Claims[0].Value, "\n")
		require.Equal(t, "jd_requirement", r.Claims[0].Kind)
		ev := r.Claims[0].Evidence[0]
		require.Equal(t, string([]rune(text)[ev.Start:ev.End]), r.Claims[0].Value)
	}
}

func TestDerivedJobLocationsRemainBoundedBeforeAllocation(t *testing.T) {
	for _, separator := range []string{"\n\n", "\r\n \t\r\n"} {
		text := strings.Repeat("a"+separator, maxBlocks+1)
		_, err := Generate(basisFor(text, "job"), text, nil)
		require.ErrorIs(t, err, ErrLimit)
	}
}

func TestLegacyAndUnknownResumeVersionsCannotClaimFullCoverage(t *testing.T) {
	text := "Go"
	in := []types.CareerStructureClaimInput{input(text, types.CareerStructureEvidenceInput{Start: 0, End: 2})}
	block := types.SourceBlock{Start: 0, End: 2, Locator: types.SourceLocator{Type: "pdf", Page: 1}}
	for _, version := range []string{"career-private-docreader/v1", "unknown-provider/v9"} {
		b := basisFor(text, "resume")
		b.ParserVersion = &version
		r, e := Review(nil, in, b, text, []types.SourceBlock{block})
		require.NoError(t, e)
		require.Equal(t, "partial", r.Claims[0].Evidence[0].Coverage)
		require.True(t, r.Claims[0].Evidence[0].Locators[0].Partial)
		r, e = Review(nil, in, b, text, nil)
		require.NoError(t, e)
		require.Equal(t, "unknown", r.Claims[0].Evidence[0].Coverage)
		require.False(t, block.Locator.Partial)
	}
}
