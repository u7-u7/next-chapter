package careeranswer

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func fixtureHit() types.CareerNativeIndexHit {
	quote := "未负责上线。Go 😀é 数据脚本。"
	return types.CareerNativeIndexHit{PolicyID: uuid.NewString(), Generation: 1, Score: 0.8, Source: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerJob, SourceSHA256: hash("whole synthetic source"), TextSHA256: hash("whole synthetic source"), SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Evidence: types.CareerStructureEvidence{Start: 100, End: 100 + len([]rune(quote)), Quote: quote, QuoteSHA256: hash(quote), Locators: []types.SourceLocator{}}}
}
func prepared(t *testing.T) *Prepared {
	t.Helper()
	p, e := Prepare("资料中是否说负责上线？", []types.CareerNativeIndexHit{fixtureHit()})
	require.NoError(t, e)
	return p
}
func output(p *Prepared) string {
	c := p.ModelInput().Candidates[0]
	a := Answer{Status: "answered", Claims: []Claim{{Text: "资料明确说未负责上线。", Citations: []Citation{{CandidateID: c.ID, Start: c.Start, End: c.Start + 5, Quote: "未负责上线"}}}}}
	raw, _ := json.Marshal(a)
	return string(raw)
}
func TestAnswerUsesOriginalAbsoluteRuneRanges(t *testing.T) {
	p := prepared(t)
	a, e := p.Parse([]byte(output(p)))
	require.NoError(t, e)
	require.Equal(t, "未负责上线", a.Claims[0].Citations[0].Quote)
	c := p.ModelInput().Candidates[0]
	runes := []rune(c.Text)
	for i, r := range runes {
		if r == '😀' {
			a.Claims[0].Citations[0] = Citation{CandidateID: "c1", Start: c.Start + i, End: c.Start + i + 4, Quote: string(runes[i : i+4])}
			break
		}
	}
	raw, _ := json.Marshal(a)
	got, e := p.Parse(raw)
	require.NoError(t, e)
	require.Equal(t, "😀é ", got.Claims[0].Citations[0].Quote)
	// The same visible text with NFC normalization is a different original range.
	a.Claims[0].Citations[0].Quote = "😀é "
	raw, _ = json.Marshal(a)
	_, e = p.Parse(raw)
	require.ErrorIs(t, e, ErrOutput)
}
func TestAnswerRejectsForgedOrAbsentEvidence(t *testing.T) {
	for _, kind := range []string{"foreign-candidate", "local-instead-absolute", "outside", "wrong-quote", "normalized", "duplicate-citation", "no-citations", "no-claims", "refusal-with-answer", "unknown-status", "many-claims", "long-claim", "long-question", "nul", "bad-utf8"} {
		t.Run(kind, func(t *testing.T) {
			p := prepared(t)
			var a Answer
			require.NoError(t, json.Unmarshal([]byte(output(p)), &a))
			c := &a.Claims[0].Citations[0]
			switch kind {
			case "foreign-candidate":
				c.CandidateID = "c9"
			case "local-instead-absolute":
				c.Start = 0
				c.End = 5
			case "outside":
				c.Start = 99
			case "wrong-quote":
				c.Quote = "负责上线"
			case "normalized":
				c.Quote = "未 负责上线"
			case "duplicate-citation":
				a.Claims[0].Citations = append(a.Claims[0].Citations, *c)
			case "no-citations":
				a.Claims[0].Citations = []Citation{}
			case "no-claims":
				a.Claims = []Claim{}
			case "refusal-with-answer":
				a.Status = "insufficient_evidence"
			case "unknown-status":
				a.Status = "verified"
			case "many-claims":
				for len(a.Claims) < 9 {
					a.Claims = append(a.Claims, a.Claims[0])
				}
			case "long-claim":
				a.Claims[0].Text = strings.Repeat("字", 1001)
			case "long-question":
				_, e := Prepare(strings.Repeat("字", 1001), []types.CareerNativeIndexHit{})
				require.ErrorIs(t, e, ErrInput)
				return
			case "nul":
				a.Claims[0].Text = "x\x00"
			case "bad-utf8":
				_, e := Prepare(string([]byte{0xff}), []types.CareerNativeIndexHit{})
				require.ErrorIs(t, e, ErrInput)
				return
			}
			raw, _ := json.Marshal(a)
			out, e := p.Parse(raw)
			require.Nil(t, out)
			require.ErrorIs(t, e, ErrOutput)
		})
	}
}
func TestStrictAnswerJSONRejectsRepairAndAmbiguousFields(t *testing.T) {
	p := prepared(t)
	valid := output(p)
	for _, raw := range []string{
		"```json\n" + valid + "\n```", valid + valid, "null", "[]", `{"status":"insufficient_evidence"}`, `{"status":"insufficient_evidence","claims":null}`, `{"status":"answered","status":"insufficient_evidence","claims":[]}`,
		strings.Replace(valid, `"status"`, `"Status"`, 1), strings.Replace(valid, `"start":100`, `"start":100.0`, 1), strings.Replace(valid, `"start":100`, `"start":null`, 1), strings.Replace(valid, `"start":100,`, "", 1), strings.Replace(valid, `"start":100`, `"start":100,"start":101`, 1), strings.Replace(valid, `"quote":`, `"url":"https://invalid.example/", "quote":`, 1),
		`{"status":"answered","claims":[{"text":"\ud800","citations":[]}]}`, `{"status":"answered","claims":[{"text":"\udc00","citations":[]}]}`, strings.Repeat(" ", MaxOutputBytes) + valid,
	} {
		t.Run(fmt.Sprintf("case-%d", len(raw)), func(t *testing.T) { a, e := p.Parse([]byte(raw)); require.Nil(t, a); require.ErrorIs(t, e, ErrOutput) })
	}
	// Escaped duplicate keys are duplicates after decoding too.
	_, e := p.Parse([]byte(`{"status":"insufficient_evidence","\u0073tatus":"answered","claims":[]}`))
	require.ErrorIs(t, e, ErrOutput)
}
func TestPreparedOwnsSourcesAndHidesPrivatePinsFromModel(t *testing.T) {
	h := fixtureHit()
	p, e := Prepare("SYNTHETIC question", []types.CareerNativeIndexHit{h})
	require.NoError(t, e)
	digest, e := p.EvidenceDigest()
	require.NoError(t, e)
	h.Source.VersionID = uuid.NewString()
	h.Evidence.Quote = "changed"
	input := p.ModelInput()
	input.Candidates[0].Text = "changed"
	got, e := p.Hit("c1")
	require.NoError(t, e)
	original := got.Source.VersionID
	got.Source.VersionID = "changed"
	again, e := p.Hit("c1")
	require.NoError(t, e)
	require.Equal(t, original, again.Source.VersionID)
	current, e := p.EvidenceDigest()
	require.NoError(t, e)
	require.Equal(t, digest, current)
	raw, _ := json.Marshal(p.ModelInput())
	require.NotContains(t, string(raw), original)
	require.NotContains(t, string(raw), again.PolicyID)
	require.NotContains(t, string(raw), again.Source.TextSHA256)
	require.Contains(t, string(raw), again.Evidence.Quote)
	require.NotContains(t, fmt.Sprintf("%+v %#v", p, *p), "SYNTHETIC")
	_, e = p.Hit("other")
	require.ErrorIs(t, e, ErrInput)
}
func TestSourcePinsHashesAndCapacityFailClosed(t *testing.T) {
	for _, kind := range []string{"policy", "generation", "version", "sourcehash", "texthash", "quotehash", "rune-length", "negative", "empty", "oversize", "score-nan", "score-inf", "schema", "provenance", "extraction", "parser", "manual-with-run", "manual-hash"} {
		t.Run(kind, func(t *testing.T) {
			h := fixtureHit()
			switch kind {
			case "policy":
				h.PolicyID = "foreign"
			case "generation":
				h.Generation = 2
			case "version":
				h.Source.VersionID = ""
			case "sourcehash":
				h.Source.SourceSHA256 = "invalid"
			case "texthash":
				h.Source.TextSHA256 = "invalid"
			case "quotehash":
				h.Evidence.QuoteSHA256 = hash("other")
			case "rune-length":
				h.Evidence.End++
			case "negative":
				h.Evidence.Start = -1
			case "empty":
				h.Evidence.Quote = ""
			case "oversize":
				h.Evidence.Quote = strings.Repeat("字", 513)
				h.Evidence.End = h.Evidence.Start + 513
				h.Evidence.QuoteSHA256 = hash(h.Evidence.Quote)
			case "score-nan":
				h.Score = math.NaN()
			case "score-inf":
				h.Score = math.Inf(1)
			case "schema":
				h.Source.SchemaVersion = "future"
			case "provenance":
				h.Source.SourceProvenance = "verified"
			case "extraction":
				h.Source.DocumentKind = types.CareerResume
				h.Source.SourceProvenance = "extracted_resume"
			case "parser":
				h.Source.SourceProvenance = "extracted_job"
				id := uuid.NewString()
				h.Source.ExtractionRunID = &id
			case "manual-with-run":
				id := uuid.NewString()
				h.Source.ExtractionRunID = &id
			case "manual-hash":
				h.Source.SourceSHA256 = hash("other")
			}
			p, e := Prepare("question", []types.CareerNativeIndexHit{h})
			require.Nil(t, p)
			require.ErrorIs(t, e, ErrInput)
		})
	}
	h := fixtureHit()
	_, e := Prepare("question", []types.CareerNativeIndexHit{h, h})
	require.ErrorIs(t, e, ErrInput)
	other := h
	other.Evidence.Start += 200
	other.Evidence.End += 200
	other.Source.VersionID = uuid.NewString()
	_, e = Prepare("question", []types.CareerNativeIndexHit{h, other})
	require.ErrorIs(t, e, ErrInput)
	hits := []types.CareerNativeIndexHit{}
	for i := 0; i < 11; i++ {
		hits = append(hits, fixtureHit())
	}
	_, e = Prepare("question", hits)
	require.ErrorIs(t, e, ErrInput)
}
func TestNoEvidenceIsExplicitLocalRefusal(t *testing.T) {
	p, e := Prepare("question", []types.CareerNativeIndexHit{})
	require.NoError(t, e)
	a, ok := p.NoEvidence()
	require.True(t, ok)
	require.Empty(t, a.Claims)
	require.Equal(t, "insufficient_evidence", a.Status)
	_, e = p.Parse([]byte(`{"status":"answered","claims":[{"text":"invented","citations":[{"candidate_id":"c1","start":0,"end":1,"quote":"x"}]}]}`))
	require.ErrorIs(t, e, ErrOutput)
	_, e = p.Parse([]byte(`{"status":"insufficient_evidence","claims":[]}`))
	require.NoError(t, e)
	for _, zero := range []*Prepared{nil, {}} {
		_, ok := zero.NoEvidence()
		require.False(t, ok)
		_, e := zero.Parse([]byte(`{"status":"insufficient_evidence","claims":[]}`))
		require.ErrorIs(t, e, ErrOutput)
		_, e = zero.EvidenceDigest()
		require.ErrorIs(t, e, ErrInput)
	}
	_, e = Prepare("question", nil)
	require.ErrorIs(t, e, ErrInput)
}

func TestExtractedResumeAndJobPinsKeepOwnedParserIdentity(t *testing.T) {
	for _, kind := range []string{types.CareerResume, types.CareerJob} {
		t.Run(kind, func(t *testing.T) {
			h := fixtureHit()
			run, parser := uuid.NewString(), "synthetic-parser-v1"
			h.Source.DocumentKind = kind
			h.Source.SourceProvenance = "extracted_" + kind
			h.Source.ExtractionRunID = &run
			h.Source.ParserVersion = &parser
			h.Source.SourceSHA256 = hash("synthetic file bytes")
			p, e := Prepare("question", []types.CareerNativeIndexHit{h})
			require.NoError(t, e)
			before, e := p.EvidenceDigest()
			require.NoError(t, e)
			run = uuid.NewString()
			parser = "changed"
			got, e := p.Hit("c1")
			require.NoError(t, e)
			require.Equal(t, "synthetic-parser-v1", *got.Source.ParserVersion)
			require.NotEqual(t, run, *got.Source.ExtractionRunID)
			after, e := p.EvidenceDigest()
			require.NoError(t, e)
			require.Equal(t, before, after)
			_, e = p.Parse([]byte(output(p)))
			require.NoError(t, e)
		})
	}
}
