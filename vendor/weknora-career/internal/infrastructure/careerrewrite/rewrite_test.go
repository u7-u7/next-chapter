package careerrewrite

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type fixtureData struct {
	resume, job *types.CareerStructure
	boundary    *types.CareerCompositionBoundaryReview
	source      *types.CareerStructureSource
	targets     []string
}

func fixture(t *testing.T) fixtureData {
	t.Helper()
	raw := "甲公司\n实习生\n参与 Go 服务开发，未独立负责。😀é\n乙公司\n计划学习缓存，未参与上线。"
	source := &types.CareerStructureSource{Basis: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerResume, SourceSHA256: strings.Repeat("a", 64), TextSHA256: digest([]byte(raw)), SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion, SourceProvenance: "extracted_resume"}, Text: raw}
	resume := &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: source.Basis, Claims: []types.CareerStructureClaim{}}
	job := &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: types.CareerStructureBasis{DocumentKind: types.CareerJob, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Claims: []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "jd_requirement", Field: "requirement", Value: "服务经验与缓存", Status: "confirmed", Origin: "manual"}}}
	boundary := &types.CareerCompositionBoundaryReview{ResumeID: resume.ID, ResumeRevision: 2, ResumeBasis: resume.Basis, JobID: job.ID, JobRevision: 2, JobBasis: job.Basis, Blocks: []types.CareerCompositionBlock{}}
	add := func(field, value, origin string, evidence bool) string {
		claim := types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: field, Value: value, Origin: origin, Status: "confirmed", Evidence: []types.CareerStructureEvidence{}}
		if evidence {
			start := len([]rune(strings.Split(raw, value)[0]))
			claim.Evidence = []types.CareerStructureEvidence{{Start: start, End: start + len([]rune(value)), Quote: value, QuoteSHA256: digest([]byte(value)), Coverage: "exact"}}
		}
		resume.Claims = append(resume.Claims, claim)
		return claim.ID
	}
	add("organization", "甲公司", "source_literal", true)
	add("role", "实习生", "source_literal", true)
	first := add("statement", "参与 Go 服务开发，未独立负责。😀é", "source_literal", true)
	boundary.Blocks = append(boundary.Blocks, types.CareerCompositionBlock{ID: uuid.NewString(), GroupIDs: []string{resume.Claims[0].GroupID, resume.Claims[1].GroupID, resume.Claims[2].GroupID}, Confirmed: true, Movable: false})
	add("organization", "乙公司", "source_literal", true)
	second := add("description", "用户确认：计划学习缓存，未参与上线。", "manual", false)
	boundary.Blocks = append(boundary.Blocks, types.CareerCompositionBlock{ID: uuid.NewString(), GroupIDs: []string{resume.Claims[3].GroupID, resume.Claims[4].GroupID}, Confirmed: true, Movable: false})
	return fixtureData{resume, job, boundary, source, []string{first, second}}
}
func (f fixtureData) prepare(t *testing.T, base *types.CareerApprovedPreview) *Prepared {
	t.Helper()
	p, e := Prepare(f.resume, f.job, f.boundary, f.source, f.targets, base)
	require.NoError(t, e)
	return p
}
func outputFor(p *Prepared) output {
	out := output{Edits: []edit{}}
	for _, target := range p.input.Targets {
		var unit types.CareerRewriteSourceUnit
		for _, block := range p.input.Blocks {
			if block.ID == target.BlockID {
				for _, candidate := range block.SourceUnits {
					if candidate.ClaimID == target.ClaimID && candidate.Kind == "user_confirmed_text" {
						unit = candidate
						break
					}
				}
			}
		}
		value := "建议：" + target.BeforeText
		out.Edits = append(out.Edits, edit{BlockID: target.BlockID, ClaimID: target.ClaimID, ProposedText: value, EvidenceLinks: []types.CareerRewriteEvidenceLink{{Start: 0, End: len([]rune(value)), References: []types.CareerRewriteReference{{UnitID: unit.ID, Start: 0, End: len([]rune(unit.Text)), Quote: unit.Text}}}}})
	}
	return out
}
func encoded(t *testing.T, v any) []byte {
	t.Helper()
	raw, e := json.Marshal(v)
	require.NoError(t, e)
	return raw
}
func decisions(p *Prepared, status string) []types.CareerProposalDecision {
	out := []types.CareerProposalDecision{}
	for _, target := range p.input.Targets {
		out = append(out, types.CareerProposalDecision{BlockID: target.BlockID, ClaimID: target.ClaimID, Status: status})
	}
	return out
}
func TestRewriteCompleteConfirmedLockedBlocksAndRealSourceUnits(t *testing.T) {
	f := fixture(t)
	p := f.prepare(t, nil)
	input := p.ModelInput()
	require.Len(t, input.Blocks, 2)
	require.Len(t, input.Blocks[0].Members, 3)
	require.Equal(t, "organization", input.Blocks[0].Members[0].Field)
	require.Len(t, input.Requirements, 1)
	for _, block := range input.Blocks {
		for _, unit := range block.SourceUnits {
			switch unit.Kind {
			case "original_quote":
				require.NotNil(t, unit.OriginalEvidence)
				require.Equal(t, unit.Text, string([]rune(f.source.Text)[unit.OriginalEvidence.Start:unit.OriginalEvidence.End]))
			case "user_confirmed_text":
				require.Nil(t, unit.OriginalEvidence)
			default:
				t.Fatalf("unexpected unit %s", unit.Kind)
			}
		}
	}
	oldReview := careercompose.BoundaryReview{ResumeID: f.resume.ID, ResumeRevision: f.resume.Revision, ResumeBasis: f.resume.Basis, JobID: f.job.ID, JobRevision: f.job.Revision, JobBasis: f.job.Basis}
	for _, b := range f.boundary.Blocks {
		oldReview.Blocks = append(oldReview.Blocks, careercompose.ConfirmedBlock{ID: b.ID, GroupIDs: b.GroupIDs, Confirmed: b.Confirmed, Movable: false})
	}
	_, e := careercompose.PrepareWithBlocks(f.resume, f.job, oldReview)
	require.ErrorIs(t, e, careercompose.ErrNoEligible)
	original := p.ModelInput()
	f.resume.Claims[0].Value = "mutated caller"
	input.Blocks[0].Members[0].BeforeText = "mutated detached"
	require.Equal(t, original, p.ModelInput())
}
func TestRewriteSelectionRejectsUnconfirmedIdentityOrBadRawBindings(t *testing.T) {
	for _, change := range []func(*fixtureData){func(f *fixtureData) { f.targets = []string{} }, func(f *fixtureData) { f.targets = append(f.targets, f.targets[0]) }, func(f *fixtureData) { f.targets[0] = f.resume.Claims[0].ID }, func(f *fixtureData) { f.resume.Claims[1].Status = "proposed" }, func(f *fixtureData) { f.boundary.Blocks[0].Confirmed = false }, func(f *fixtureData) { f.source.Text += " changed" }, func(f *fixtureData) { f.resume.Claims[2].Evidence[0].QuoteSHA256 = strings.Repeat("0", 64) }} {
		f := fixture(t)
		change(&f)
		_, e := Prepare(f.resume, f.job, f.boundary, f.source, f.targets, nil)
		require.Error(t, e)
	}
	f := fixture(t)
	f.targets = make([]string, 21)
	_, e := Prepare(f.resume, f.job, f.boundary, f.source, f.targets, nil)
	require.ErrorIs(t, e, ErrLimit)
	_, e = (&Prepared{}).Parse([]byte("{}"))
	require.ErrorIs(t, e, ErrInvalid)
}
func TestRewriteStrictTargetSetEvidenceAndUnicode(t *testing.T) {
	p := fixture(t).prepare(t, nil)
	good := outputFor(p)
	proposal, e := p.Parse(encoded(t, good))
	require.NoError(t, e)
	require.Len(t, proposal.Suggestions(), 2)
	for _, s := range proposal.Suggestions() {
		require.Equal(t, "pending", s.Status)
		require.Equal(t, "not_verified", s.SemanticSupport)
	}
	for _, scenario := range []string{"missing", "duplicate", "foreign_claim", "foreign_block", "cross_block_unit", "bad_quote", "rune_range", "uncovered", "null_links", "unknown", "case", "float", "surrogate", "trailing"} {
		t.Run(scenario, func(t *testing.T) {
			value := clone(good)
			switch scenario {
			case "missing":
				value.Edits = value.Edits[:1]
			case "duplicate":
				value.Edits[1] = value.Edits[0]
			case "foreign_claim":
				value.Edits[0].ClaimID = uuid.NewString()
			case "foreign_block":
				value.Edits[0].BlockID = value.Edits[1].BlockID
			case "cross_block_unit":
				value.Edits[0].EvidenceLinks[0].References[0].UnitID = value.Edits[1].EvidenceLinks[0].References[0].UnitID
			case "bad_quote":
				value.Edits[0].EvidenceLinks[0].References[0].Quote = "untrue"
			case "rune_range":
				value.Edits[0].EvidenceLinks[0].References[0].End = len(value.Edits[0].EvidenceLinks[0].References[0].Quote)
			case "uncovered":
				value.Edits[0].EvidenceLinks[0].Start = 1
			case "null_links":
				value.Edits[0].EvidenceLinks = nil
			}
			raw := encoded(t, value)
			switch scenario {
			case "unknown":
				raw = []byte(strings.Replace(string(raw), `"edits":`, `"fact_verified":true,"edits":`, 1))
			case "case":
				raw = []byte(strings.Replace(string(raw), `"proposed_text":`, `"Proposed_Text":`, 1))
			case "float":
				raw = []byte(strings.Replace(string(raw), `"start":0`, `"start":0.0`, 1))
			case "surrogate":
				raw = []byte(strings.Replace(string(raw), "建议", `\ud800`, 1))
			case "trailing":
				raw = append(raw, []byte("{}")...)
			}
			_, e := p.Parse(raw)
			require.Error(t, e)
		})
	}
	oversized := clone(good)
	oversized.Edits[0].ProposedText = strings.Repeat("甲", 4001)
	_, e = p.Parse(encoded(t, oversized))
	require.ErrorIs(t, e, ErrLimit)
	_, e = p.Parse(make([]byte, MaxOutputBytes+1))
	require.ErrorIs(t, e, ErrLimit)
}
func TestRewriteDecisionsRenderFullDocumentAndExplicitBase(t *testing.T) {
	f := fixture(t)
	p := f.prepare(t, nil)
	proposal, e := p.Parse(encoded(t, outputFor(p)))
	require.NoError(t, e)
	pending, e := proposal.Preview(decisions(p, "pending"))
	require.NoError(t, e)
	require.False(t, pending.CanApprove)
	_, e = proposal.BuildApprovedDocument(decisions(p, "pending"))
	require.Error(t, e)
	accepted, e := proposal.Preview(decisions(p, "accepted"))
	require.NoError(t, e)
	require.True(t, accepted.CanApprove)
	require.Len(t, accepted.RenderedBlocks, 2)
	require.Equal(t, f.resume.Claims[0].Value, accepted.RenderedBlocks[0].Members[0].Text)
	require.Equal(t, "user_accepted_model", accepted.RenderedBlocks[0].Members[2].Origin)
	doc, e := proposal.BuildApprovedDocument(decisions(p, "accepted"))
	require.NoError(t, e)
	require.Equal(t, accepted.RenderedDigest, digest(encoded(t, doc)))
	groups := p.Groups()
	base := &types.CareerApprovedPreview{Version: types.CareerApprovedComposition{ID: uuid.NewString(), Operation: types.CareerGenerationRewrite, Basis: types.CareerMatchBasis{Resume: types.CareerMatchPin{StructureID: f.resume.ID, Revision: 2, Source: f.resume.Basis}, Job: types.CareerMatchPin{StructureID: f.job.ID, Revision: 2, Source: f.job.Basis}}}, Groups: []types.CareerCompositionGroup{}, BlockOrder: []string{groups[1].ID, groups[0].ID}, RewriteDocument: clone(doc)}
	base.Version.BlockOrder = append([]string(nil), base.BlockOrder...)
	for _, index := range []int{1, 0} {
		g := groups[index]
		base.Groups = append(base.Groups, types.CareerCompositionGroup{ID: g.ID, Kind: g.Kind, Members: g.Members, Eligible: g.Eligible})
	}
	base.RewriteDocument.Blocks[0], base.RewriteDocument.Blocks[1] = base.RewriteDocument.Blocks[1], base.RewriteDocument.Blocks[0]
	next := f.prepare(t, base)
	require.Equal(t, base.BlockOrder, next.BlockOrder())
	require.Equal(t, *next.ModelInput().BaseApprovedID, base.Version.ID)
	require.Equal(t, accepted.RenderedBlocks[0].Members[2].Text, next.input.Targets[0].BeforeText)
	found := false
	for _, unit := range next.input.Blocks[0].SourceUnits {
		found = found || unit.Kind == "user_approved_rewrite"
	}
	require.True(t, found)
	nextProposal, e := next.Parse(encoded(t, outputFor(next)))
	require.NoError(t, e)
	rejected, e := nextProposal.Preview(decisions(next, "rejected"))
	require.NoError(t, e)
	require.Equal(t, base.RewriteDocument.Blocks, rejected.RenderedBlocks)
	require.True(t, rejected.CanApprove)
	poisonedValue := *base
	poisonedValue.RewriteDocument = clone(base.RewriteDocument)
	poisoned := &poisonedValue
	poisoned.RewriteDocument.Blocks[1].Members[0].Text = "invented organization"
	poisoned.RewriteDocument.Blocks[1].Members[0].Origin = "user_accepted_model"
	_, e = Prepare(f.resume, f.job, f.boundary, f.source, f.targets, poisoned)
	require.Error(t, e)
}
func TestRewriteCitationMechanicsNeverClaimSemanticEquivalence(t *testing.T) {
	f := fixture(t)
	f.targets = f.targets[1:]
	f.resume.Claims[4].Value = "我协助同事完成开发，未独立负责。"
	p := f.prepare(t, nil)
	value := outputFor(p)
	// The actors are swapped while the words and negation remain present.
	// Valid quotation mechanics and protected literals cannot prove attribution.
	value.Edits[0].ProposedText = "同事协助我完成开发，未独立负责。"
	value.Edits[0].EvidenceLinks[0].End = len([]rune(value.Edits[0].ProposedText))
	proposal, e := p.Parse(encoded(t, value))
	require.NoError(t, e)
	require.Equal(t, "not_verified", proposal.Suggestions()[0].SemanticSupport)
	require.Equal(t, "pending", proposal.Suggestions()[0].Status)
}

func TestRewriteProtectsPerTargetNumericAndEmailLiteralMultisets(t *testing.T) {
	for _, tc := range []struct {
		name, before, proposed string
		valid                  bool
	}{
		{"numeric paraphrase", "记录了3个步骤并复核3次，用时20分钟。", "用时20分钟记录3个步骤，并进行了3次复核。", true},
		{"numeric change", "记录了3个步骤", "记录了300个步骤", false},
		{"numeric addition", "记录了步骤", "记录了3个步骤", false},
		{"numeric deletion", "记录了3个步骤", "记录了步骤", false},
		{"numeric repetition", "记录了3个步骤", "记录了3个步骤并复核3次", false},
		{"numeric count deletion", "记录3个步骤并复核3次", "记录3个步骤并复核", false},
		{"numeric spelling", "记录了03个步骤", "记录了3个步骤", false},
		{"numeric Chinese spelling unsupported", "记录了3个步骤", "记录了三个步骤", false},
		{"email paraphrase", "通过cv+jobs@example.com联系，与a.b@sub.example.org复核。", "与a.b@sub.example.org复核，并通过cv+jobs@example.com联系。", true},
		{"email change", "联系cv+jobs@example.com", "联系cv+jobs@example.org", false},
		{"email case change", "联系CV@example.com", "联系cv@example.com", false},
		{"email addition", "通过邮件联系", "通过cv@example.com联系", false},
		{"email deletion", "联系cv@example.com", "通过邮件联系", false},
		{"email repetition", "联系cv@example.com", "联系cv@example.com并抄送cv@example.com", false},
		{"email count deletion", "联系cv@example.com并抄送cv@example.com", "联系cv@example.com", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t)
			f.targets = f.targets[1:]
			f.resume.Claims[4].Value = tc.before
			f.job.Claims[0].Value = tc.proposed // JD content cannot authorize a literal change.
			p := f.prepare(t, nil)
			out := outputFor(p)
			out.Edits[0].ProposedText = tc.proposed
			out.Edits[0].EvidenceLinks[0].End = len([]rune(tc.proposed))
			proposal, e := p.Parse(encoded(t, out))
			if tc.valid {
				require.NoError(t, e)
				require.Equal(t, "not_verified", proposal.Suggestions()[0].SemanticSupport)
			} else {
				require.ErrorIs(t, e, ErrInvalid)
			}
		})
	}
	f := fixture(t)
	for i, value := range map[int]string{2: "记录3个步骤", 4: "记录300个步骤"} {
		f.resume.Claims[i].Value, f.resume.Claims[i].Origin = value, "manual"
		f.resume.Claims[i].Evidence = nil
	}
	p := f.prepare(t, nil)
	out := outputFor(p)
	out.Edits[0].ProposedText, out.Edits[1].ProposedText = out.Edits[1].ProposedText, out.Edits[0].ProposedText
	for i := range out.Edits {
		out.Edits[i].EvidenceLinks[0].End = len([]rune(out.Edits[i].ProposedText))
	}
	_, e := p.Parse(encoded(t, out))
	require.ErrorIs(t, e, ErrInvalid, "an unchanged batch-wide multiset cannot authorize swapping literals between targets")
}

func TestRewriteBatchAndCapacityLimitsAreExplicit(t *testing.T) {
	f := fixture(t)
	for i := 0; i < 18; i++ {
		claim := types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "description", Value: "用户确认附加叙述", Origin: "manual", Status: "confirmed", Evidence: []types.CareerStructureEvidence{}}
		f.resume.Claims = append(f.resume.Claims, claim)
		f.boundary.Blocks[1].GroupIDs = append(f.boundary.Blocks[1].GroupIDs, claim.GroupID)
		f.targets = append(f.targets, claim.ID)
	}
	p := f.prepare(t, nil)
	require.Len(t, p.ModelInput().Targets, 20)
	good := outputFor(p)
	_, e := p.Parse(encoded(t, good))
	require.NoError(t, e)
	for i := 0; i < 3; i++ {
		good.Edits[i].ProposedText = strings.Repeat("😀", 4000)
		good.Edits[i].EvidenceLinks[0].End = 4000
	}
	_, e = p.Parse(encoded(t, good))
	require.ErrorIs(t, e, ErrLimit, "total proposed text cannot exceed 32KiB")
	f = fixture(t)
	for i := 0; i < 40; i++ {
		claim := types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "description", Value: strings.Repeat("甲", 4000), Origin: "manual", Status: "confirmed", Evidence: []types.CareerStructureEvidence{}}
		f.resume.Claims = append(f.resume.Claims, claim)
		f.boundary.Blocks[1].GroupIDs = append(f.boundary.Blocks[1].GroupIDs, claim.GroupID)
	}
	_, e = Prepare(f.resume, f.job, f.boundary, f.source, f.targets, nil)
	require.ErrorIs(t, e, ErrLimit, "complete context is rejected rather than truncated")
}

func TestRewritePresentationUsesReferencedUnitsAndBoundsTotalSizeBeforeSuccess(t *testing.T) {
	p := fixture(t).prepare(t, nil)
	out := outputFor(p)
	proposal, e := p.Parse(encoded(t, out))
	require.NoError(t, e)
	for i, suggestion := range proposal.Suggestions() {
		require.Len(t, suggestion.SourceUnits, 1)
		require.Equal(t, out.Edits[i].EvidenceLinks[0].References[0].UnitID, suggestion.SourceUnits[0].ID)
	}
	f := fixture(t)
	f.targets = f.targets[1:]
	for i := 0; i < 19; i++ {
		claim := types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "description", Value: "甲", Origin: "manual", Status: "confirmed", Evidence: []types.CareerStructureEvidence{}}
		f.resume.Claims = append(f.resume.Claims, claim)
		f.boundary.Blocks[1].GroupIDs = append(f.boundary.Blocks[1].GroupIDs, claim.GroupID)
		f.targets = append(f.targets, claim.ID)
	}
	for i := 0; i < 5; i++ {
		claim := types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "organization", Value: strings.Repeat("甲", 4000), Origin: "manual", Status: "confirmed", Evidence: []types.CareerStructureEvidence{}}
		f.resume.Claims = append(f.resume.Claims, claim)
		f.boundary.Blocks[1].GroupIDs = append(f.boundary.Blocks[1].GroupIDs, claim.GroupID)
	}
	p = f.prepare(t, nil)
	references := []types.CareerRewriteReference{}
	for _, unit := range p.ModelInput().Blocks[0].SourceUnits {
		if len([]rune(unit.Text)) == 4000 {
			references = append(references, types.CareerRewriteReference{UnitID: unit.ID, Start: 0, End: 1, Quote: "甲"})
		}
	}
	require.Len(t, references, 5)
	response := outputFor(p)
	for i := range response.Edits {
		response.Edits[i].ProposedText = "甲"
		response.Edits[i].EvidenceLinks = []types.CareerRewriteEvidenceLink{{Start: 0, End: 1, References: references}}
	}
	_, e = p.Parse(encoded(t, response))
	require.ErrorIs(t, e, ErrLimit, "a syntactically small response cannot create an oversized review payload")
}

func deterministicFixture(t *testing.T) fixtureData {
	f := fixture(t)
	v := struct {
		Resume, Job *types.CareerStructure
		Boundary    *types.CareerCompositionBoundaryReview
		Source      *types.CareerStructureSource
		Targets     []string
	}{f.resume, f.job, f.boundary, f.source, f.targets}
	identities := map[string]string{}
	raw := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`).ReplaceAllStringFunc(string(encoded(t, v)), func(old string) string {
		if identities[old] == "" {
			identities[old] = fmt.Sprintf("00000000-0000-4000-8000-%012d", len(identities)+1)
		}
		return identities[old]
	})
	require.NoError(t, json.Unmarshal([]byte(raw), &v))
	return fixtureData{v.Resume, v.Job, v.Boundary, v.Source, v.Targets}
}
func TestRewriteLegacyCanonicalBytesGolden(t *testing.T) {
	p := deterministicFixture(t).prepare(t, nil)
	payload, output := digest(encoded(t, p.ModelInput())), digest(encoded(t, outputFor(p)))
	t.Logf("legacy payload=%s output=%s", payload, output)
	require.Equal(t, "9be478119432d312afd0466f6e2eafed4dc9acfcdeafdd69b153fac60155be52", payload)
	require.Equal(t, "986051c7a2e3606ffc07322eda5f094d0b38a7829db577561a0c48b3303fea18", output)
}
func TestRewriteReasonOptInRequiresBoundedReasonAndNeverExportsIt(t *testing.T) {
	f := fixture(t)
	p, e := Prepare(f.resume, f.job, f.boundary, f.source, f.targets, nil, true)
	require.NoError(t, e)
	require.Equal(t, "career-text-rewrite-input/v2", p.ModelInput().SchemaVersion)
	raw := encoded(t, outputFor(p))
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	for _, v := range out["edits"].([]any) {
		v.(map[string]any)["reason"] = "SYNTHETIC: clarify wording; not a factual verification."
	}
	proposal, e := p.Parse(encoded(t, out))
	require.NoError(t, e)
	require.Contains(t, string(encoded(t, proposal.Suggestions())), `"reason"`)
	document, e := proposal.BuildApprovedDocument(decisions(p, "accepted"))
	require.NoError(t, e)
	require.NotContains(t, string(encoded(t, document)), `"reason"`)
	require.NotContains(t, string(encoded(t, document)), "clarify wording")
}

func TestRewriteReasonModeStrictAndTextOnly(t *testing.T) {
	f := deterministicFixture(t)
	legacy := f.prepare(t, nil)
	modern, e := Prepare(f.resume, f.job, f.boundary, f.source, f.targets, nil, true)
	require.NoError(t, e)
	var good map[string]any
	require.NoError(t, json.Unmarshal(encoded(t, outputFor(modern)), &good))
	for _, item := range good["edits"].([]any) {
		item.(map[string]any)["reason"] = "SYNTHETIC concise edit explanation; unverified."
	}
	_, e = legacy.Parse(encoded(t, good))
	require.Error(t, e)
	_, e = modern.Parse(encoded(t, outputFor(modern)))
	require.Error(t, e)
	for _, bad := range []any{"", "  ", strings.Repeat("甲", 601), "bad\x00reason", "bad\u202ereason", nil, 42} {
		var changed map[string]any
		require.NoError(t, json.Unmarshal(encoded(t, good), &changed))
		changed["edits"].([]any)[0].(map[string]any)["reason"] = bad
		_, e = modern.Parse(encoded(t, changed))
		require.Error(t, e)
	}
	valid, e := modern.Parse(encoded(t, good))
	require.NoError(t, e)
	first, e := valid.Preview(decisions(modern, "accepted"))
	require.NoError(t, e)
	good["edits"].([]any)[0].(map[string]any)["reason"] = strings.Repeat("甲", 600)
	second, e := modern.Parse(encoded(t, good))
	require.NoError(t, e)
	view, e := second.Preview(decisions(modern, "accepted"))
	require.NoError(t, e)
	require.Equal(t, first.RenderedDigest, view.RenderedDigest)
	require.NotContains(t, string(encoded(t, view.RenderedBlocks)), "reason")
	good["edits"].([]any)[0].(map[string]any)["hidden_reasoning"] = "not allowed"
	_, e = modern.Parse(encoded(t, good))
	require.Error(t, e)
}
