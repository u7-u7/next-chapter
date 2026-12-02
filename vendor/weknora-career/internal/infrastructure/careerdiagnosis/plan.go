// Package careerdiagnosis validates full extracted-text coverage and original
// evidence. It neither authorizes transmission nor verifies semantic claims.
package careerdiagnosis

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

const MaxSourceBytes = 1 << 20
const MaxResultBytes = 8192
const MaxFindings = 32
const MaxChildren = 8

func Digest(text string) string { s := sha256.Sum256([]byte(text)); return hex.EncodeToString(s[:]) }
func canonicalID(value string) bool {
	id, e := uuid.Parse(value)
	return e == nil && id != uuid.Nil && id.String() == value
}
func validHash(value string) bool {
	b, e := hex.DecodeString(value)
	return e == nil && len(b) == 32 && strings.ToLower(value) == value
}

// Byte bounds are deliberately conservative. A configured token window is not
// a provider tokenizer guarantee; a provider rejection remains a failed call.
func ValidateProfile(p types.CareerDiagnosisProfile) error {
	if p.CoreBytes < 4096 || p.CoreBytes > 16384 || p.MaxOutputTokens < 512 || p.MaxOutputTokens > 4096 || p.MaxInputBytes < 7*p.CoreBytes+8192 || p.MaxInputBytes > 131072 || p.ContextWindow < p.MaxInputBytes+p.MaxOutputTokens+1024 {
		return types.ErrCareerDiagnosisUnavailable
	}
	return nil
}
func CanonicalReview(review *types.CareerStructure) (string, error) {
	if review == nil {
		return "", nil
	}
	if !canonicalID(review.ID) || review.Revision < 1 || review.Revision > types.CareerStructureMaxRevisions {
		return "", types.ErrCareerDiagnosisInvalid
	}
	payload := struct {
		Claims      []types.CareerStructureClaim      `json:"claims"`
		Diagnostics []types.CareerStructureDiagnostic `json:"diagnostics"`
	}{review.Claims, review.Diagnostics}
	raw, e := json.Marshal(payload)
	if e != nil || len(raw) > MaxSourceBytes {
		return "", types.ErrCareerDiagnosisLimit
	}
	// json.Marshal replaces invalid string bytes. A canonical review must be
	// lossless, including every user value, origin, decision and stored evidence.
	var decoded struct {
		Claims      []types.CareerStructureClaim      `json:"claims"`
		Diagnostics []types.CareerStructureDiagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(raw, &decoded) != nil || !reflect.DeepEqual(payload, decoded) {
		return "", types.ErrCareerDiagnosisInvalid
	}
	return string(raw), nil
}
func validateSource(s *types.CareerDiagnosisSource) error {
	if s == nil || s.Original == nil {
		return types.ErrCareerDiagnosisInvalid
	}
	o := s.Original
	if o.Basis.DocumentKind != types.CareerResume || len(o.Text) == 0 || len(o.Text) > MaxSourceBytes || strings.TrimSpace(o.Text) == "" {
		return types.ErrCareerDiagnosisInvalid
	}
	if _, e := careerstructure.LocateEvidence(o.Basis, o.Text, o.Blocks, nil); e != nil {
		return types.ErrCareerDiagnosisInvalid
	}
	if s.Review != nil && !reflect.DeepEqual(s.Review.Basis, o.Basis) {
		return types.ErrCareerDiagnosisInvalid
	}
	_, e := CanonicalReview(s.Review)
	return e
}
func sourceText(s *types.CareerDiagnosisSource, channel string) (string, error) {
	if channel == "original" {
		return s.Original.Text, nil
	}
	if channel == "user_review" && s.Review != nil {
		return CanonicalReview(s.Review)
	}
	return "", types.ErrCareerDiagnosisInvalid
}
func partition(text string, budget int) ([]types.CareerDiagnosisRange, error) {
	runes := []rune(text)
	offsets := make([]int, len(runes)+1)
	for i, r := range runes {
		offsets[i+1] = offsets[i] + utf8.RuneLen(r)
	}
	cores := []types.CareerDiagnosisRange{}
	for start := 0; start < len(runes); {
		end := start
		for end < len(runes) && offsets[end+1]-offsets[start] <= budget {
			end++
		}
		if end == start {
			return nil, types.ErrCareerDiagnosisLimit
		}
		if end < len(runes) {
			for candidate := end; candidate > start && offsets[candidate]-offsets[start] >= budget*95/100; candidate-- {
				if runes[candidate-1] == '\n' {
					end = candidate
					break
				}
			}
		}
		cores = append(cores, types.CareerDiagnosisRange{Start: start, End: end})
		if len(cores) > types.CareerDiagnosisMaxLeaves/2 {
			return nil, types.ErrCareerDiagnosisLimit
		}
		start = end
	}
	return cores, nil
}

// Plan walks the actual source, never the limited human-review claim set. Every
// core contains its original whitespace and forms one contiguous rune partition.
func Plan(s *types.CareerDiagnosisSource, p types.CareerDiagnosisProfile) (types.CareerDiagnosisPlan, error) {
	var out types.CareerDiagnosisPlan
	if e := ValidateProfile(p); e != nil {
		return out, e
	}
	if e := validateSource(s); e != nil {
		return out, e
	}
	original := s.Original
	cores, e := partition(original.Text, p.CoreBytes)
	if e != nil {
		return out, e
	}
	out = types.CareerDiagnosisPlan{Protocol: types.CareerDiagnosisProtocol, TextRunes: utf8.RuneCountInString(original.Text), TextBytes: len(original.Text), TextSHA256: original.Basis.TextSHA256, Cores: cores, ReviewCores: []types.CareerDiagnosisRange{}}
	if s.Review != nil {
		review, e := CanonicalReview(s.Review)
		if e != nil {
			return out, e
		}
		out.ReviewCores, e = partition(review, p.CoreBytes)
		if e != nil {
			return out, e
		}
		out.ReviewRunes = utf8.RuneCountInString(review)
		out.ReviewBytes = len(review)
		out.ReviewTextSHA256 = Digest(review)
	}
	out.MaxCalls = 2*(len(out.Cores)+len(out.ReviewCores)) - 1
	if out.MaxCalls > types.CareerDiagnosisMaxCalls {
		return types.CareerDiagnosisPlan{}, types.ErrCareerDiagnosisLimit
	}
	return out, nil
}
func ValidatePlan(p types.CareerDiagnosisPlan, s *types.CareerDiagnosisSource, profile types.CareerDiagnosisProfile) error {
	expected, e := Plan(s, profile)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(expected, p) {
		return types.ErrCareerDiagnosisInvalid
	}
	return nil
}

func ValidateInput(in *types.CareerDiagnosisInput, s *types.CareerDiagnosisSource) error {
	if validateSource(s) != nil || in == nil || in.Protocol != types.CareerDiagnosisProtocol || !canonicalID(in.CallID) || !reflect.DeepEqual(in.Basis, s.Original.Basis) {
		return types.ErrCareerDiagnosisInvalid
	}
	if s.Review == nil {
		if in.Review != nil {
			return types.ErrCareerDiagnosisInvalid
		}
	} else if in.Review == nil || in.Review.StructureID != s.Review.ID || in.Review.Revision != s.Review.Revision {
		return types.ErrCareerDiagnosisInvalid
	}
	switch in.Kind {
	case "leaf":
		text, e := sourceText(s, in.Channel)
		if e != nil {
			return e
		}
		if in.Core == nil || in.Core.Start < 0 || in.Core.End <= in.Core.Start || in.Core.End > utf8.RuneCountInString(text) || len(in.Children) != 0 {
			return types.ErrCareerDiagnosisInvalid
		}
		if in.Text != string([]rune(text)[in.Core.Start:in.Core.End]) {
			return types.ErrCareerDiagnosisInvalid
		}
	case "summary":
		if in.Channel != "aggregate" || in.Core != nil || in.Text != "" || len(in.Children) < 2 || len(in.Children) > MaxChildren {
			return types.ErrCareerDiagnosisInvalid
		}
		seen := map[string]bool{}
		for _, child := range in.Children {
			if !canonicalID(child.ID) || seen[child.ID] || child.Result.Protocol != types.CareerDiagnosisProtocol || !child.Result.Complete || !validText(child.Result.Summary, 1000) || child.Result.Findings == nil || len(child.Result.Findings) > MaxFindings {
				return types.ErrCareerDiagnosisInvalid
			}
			seen[child.ID] = true
			for _, finding := range child.Result.Findings {
				if finding.CallID != child.ID || validateStoredFinding(finding, s) != nil {
					return types.ErrCareerDiagnosisInvalid
				}
			}
		}
	default:
		return types.ErrCareerDiagnosisInvalid
	}
	return nil
}
