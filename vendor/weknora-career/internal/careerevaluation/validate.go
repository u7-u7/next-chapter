// Package careerevaluation computes bounded metrics over explicitly imported human
// observations. It has no provider, network, clock, persistence or authorization.
package careerevaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func invalid() error                        { return types.ErrCareerEvaluationInvalid }
func id(s string) bool                      { u, e := uuid.Parse(s); return e == nil && u != uuid.Nil && u.String() == s }
func text(s string, n int, empty bool) bool { return types.InterviewTextValid(s, n, empty) }
func digest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func budget(v any, max int) error {
	b, e := json.Marshal(v)
	if e != nil {
		return invalid()
	}
	if len(b) > max {
		return types.ErrCareerEvaluationLimit
	}
	return nil
}
func evidenceInput(e types.CareerEvaluationEvidenceInput) bool {
	if e.SourceKind == "memory" {
		return id(e.ID) && e.MemoryRef != nil && id(e.MemoryRef.MemoryID) && e.MemoryRef.Revision >= 2 && e.MemoryRef.Revision <= types.CareerMemoryMaxRevisions && e.DocumentKind == "" && e.DocumentID == "" && e.VersionID == "" && e.ExtractionRunID == nil && e.Start == 0 && e.End == 0
	}
	if (e.SourceKind != "" && e.SourceKind != "document") || e.MemoryRef != nil {
		return false
	}
	if !id(e.ID) || !id(e.DocumentID) || !id(e.VersionID) || e.Start < 0 || e.End <= e.Start || e.End > 1024*1024 || e.End-e.Start > types.CareerEvaluationMaxSpanRunes {
		return false
	}
	switch e.DocumentKind {
	case types.CareerJob:
		return e.ExtractionRunID == nil || id(*e.ExtractionRunID)
	case types.CareerResume:
		return e.ExtractionRunID != nil && id(*e.ExtractionRunID)
	}
	return false
}
func ValidateContent(c types.CareerEvaluationDatasetContent) error {
	if e := budget(c, types.CareerEvaluationMaxRequestBytes); e != nil {
		return e
	}
	if !text(c.Title, types.CareerEvaluationMaxTitleRunes, false) {
		return invalid()
	}
	if len(c.Evidence) > types.CareerEvaluationMaxEvidence || len(c.Cases) < 1 || len(c.Cases) > types.CareerEvaluationMaxCases {
		return types.ErrCareerEvaluationLimit
	}
	evidence := map[string]bool{}
	for _, e := range c.Evidence {
		if !evidenceInput(e) || evidence[e.ID] {
			return invalid()
		}
		evidence[e.ID] = true
	}
	cases := map[string]bool{}
	for _, c := range c.Cases {
		if !id(c.ID) || cases[c.ID] || !text(c.Question, types.CareerEvaluationMaxQuestionRunes, false) || !text(c.ReferenceAnswer, types.CareerEvaluationMaxAnswerRunes, true) {
			return invalid()
		}
		cases[c.ID] = true
		if len(c.RelevantEvidenceIDs) > types.CareerEvaluationMaxEvidence {
			return types.ErrCareerEvaluationLimit
		}
		if c.AnnotationState != "unlabeled" && c.AnnotationState != "human_confirmed" {
			return invalid()
		}
		if c.AnnotationState == "unlabeled" && (len(c.RelevantEvidenceIDs) > 0 || c.ReferenceAnswer != "") {
			return invalid()
		}
		seen := map[string]bool{}
		for _, v := range c.RelevantEvidenceIDs {
			if !evidence[v] || seen[v] {
				return invalid()
			}
			seen[v] = true
		}
	}
	return nil
}

// EvidenceUnitKey is a duplicate-detection key, never a source access capability.
// In particular a second extraction of identical text does not make a new unit.
func EvidenceUnitKey(e types.CareerEvaluationEvidence) (string, error) {
	if e.SourceKind == "memory" {
		if !memoryEvidence(e) {
			return "", invalid()
		}
		raw, _ := json.Marshal(struct {
			Kind, Memory string
			Revision     int64
			ContentHash  string
		}{"memory", e.MemoryRef.MemoryID, e.MemoryRef.Revision, e.MemoryBasis.ContentSHA256})
		return hash(string(raw)), nil
	}
	if !evidenceInput(e.CareerEvaluationEvidenceInput) || !digest(e.Basis.TextSHA256) || e.Basis.DocumentID != e.DocumentID || e.Basis.VersionID != e.VersionID {
		return "", invalid()
	}
	raw, _ := json.Marshal(struct {
		Document, Version, TextHash string
		Start, End                  int
	}{e.DocumentID, e.VersionID, e.Basis.TextSHA256, e.Start, e.End})
	return hash(string(raw)), nil
}
func ValidateSnapshot(s *types.CareerEvaluationDatasetSnapshot) error {
	if s == nil || !id(s.ID) || s.Revision < 1 || s.Revision > types.CareerEvaluationMaxRevisions || s.CreatedAt.IsZero() || s.UpdatedAt.IsZero() || s.UpdatedAt.Before(s.CreatedAt) {
		return invalid()
	}
	if e := budget(s, types.CareerEvaluationMaxSnapshotBytes); e != nil {
		return e
	}
	c := types.CareerEvaluationDatasetContent{Title: s.Title, Cases: s.Cases, Evidence: make([]types.CareerEvaluationEvidenceInput, 0, len(s.Evidence))}
	for _, e := range s.Evidence {
		c.Evidence = append(c.Evidence, e.CareerEvaluationEvidenceInput)
	}
	if e := ValidateContent(c); e != nil {
		return e
	}
	keys := map[string]bool{}
	for _, e := range s.Evidence {
		if e.SourceKind == "memory" {
			if !memoryEvidence(e) {
				return invalid()
			}
			key, err := EvidenceUnitKey(e)
			if err != nil || keys[key] {
				return invalid()
			}
			keys[key] = true
			continue
		}
		b := e.Basis
		if e.MemoryBasis != nil || b.DocumentKind != e.DocumentKind || b.DocumentID != e.DocumentID || b.VersionID != e.VersionID || !reflect.DeepEqual(b.ExtractionRunID, e.ExtractionRunID) || !digest(b.SourceSHA256) || !digest(b.TextSHA256) || b.SchemaVersion != types.CareerStructureSchemaVersion || b.RulesetVersion != types.CareerStructureRulesetVersion {
			return invalid()
		}
		if e.DocumentKind == types.CareerJob && e.ExtractionRunID == nil {
			if b.SourceProvenance != "provided_job_text" || b.ParserVersion != nil || b.SourceSHA256 != b.TextSHA256 {
				return invalid()
			}
		} else {
			provenance := "extracted_resume"
			if e.DocumentKind == types.CareerJob {
				provenance = "extracted_job"
			}
			if b.SourceProvenance != provenance || b.ParserVersion == nil || !text(*b.ParserVersion, 200, false) {
				return invalid()
			}
		}
		// Source authorization and full-text hash/substring rehydration remain the repo's
		// responsibility. Local validation only checks the supplied exact quote binding.
		if !text(e.Quote, types.CareerEvaluationMaxSpanRunes, true) || utf8.RuneCountInString(e.Quote) != e.End-e.Start || e.QuoteSHA256 != hash(e.Quote) {
			return invalid()
		}
		key, err := EvidenceUnitKey(e)
		if err != nil || keys[key] {
			return invalid()
		}
		keys[key] = true
	}
	return nil
}

func memoryEvidence(e types.CareerEvaluationEvidence) bool {
	b := e.MemoryBasis
	return evidenceInput(e.CareerEvaluationEvidenceInput) && e.SourceKind == "memory" && b != nil && b.MemoryID == e.MemoryRef.MemoryID && b.Revision == e.MemoryRef.Revision && digest(b.ContentSHA256) && e.Basis == (types.CareerStructureBasis{}) && text(e.Quote, types.CareerMemoryMaxContentRunes, false) && e.QuoteSHA256 == hash(e.Quote) && b.ContentSHA256 == e.QuoteSHA256 && e.Locators != nil && len(e.Locators) == 0
}
func validateObservation(s *types.CareerEvaluationDatasetSnapshot, in types.CareerEvaluationObservationContent) error {
	if e := budget(in, types.CareerEvaluationMaxRequestBytes); e != nil {
		return e
	}
	if in.DatasetRevision != s.Revision || in.K < 1 || in.K > 100 || !text(in.ProviderLabel, types.CareerEvaluationMaxProviderRunes, true) || len(in.Cases) != len(s.Cases) {
		return invalid()
	}
	cases := map[string]bool{}
	for _, c := range s.Cases {
		cases[c.ID] = true
	}
	evidence := map[string]bool{}
	for _, e := range s.Evidence {
		evidence[e.ID] = true
	}
	seen := map[string]bool{}
	for _, c := range in.Cases {
		if !cases[c.CaseID] || seen[c.CaseID] {
			return invalid()
		}
		seen[c.CaseID] = true
		if len(c.RetrievedEvidenceIDs) > types.CareerEvaluationMaxResults || len(c.Citations) > types.CareerEvaluationMaxCitations {
			return types.ErrCareerEvaluationLimit
		}
		limit := types.CareerEvaluationMaxAnswerRunes
		if c.GeneratedAnswer != nil {
			// Up to eight preserved claims are separated by seven newlines.
			limit += 7
			if c.State != "observed" {
				return invalid()
			}
		}
		if c.GeneratedReview != nil || !text(c.Answer, limit, true) {
			return invalid()
		}
		if c.ReportedLatencyMS != nil && (*c.ReportedLatencyMS < 0 || *c.ReportedLatencyMS > types.CareerEvaluationMaxLatencyMS) {
			return invalid()
		}
		switch c.State {
		case "not_observed":
			if c.Reason != "not_attempted" && c.Reason != "output_unavailable" && c.Reason != "manually_omitted" {
				return invalid()
			}
			if len(c.RetrievedEvidenceIDs) != 0 || c.Answer != "" || len(c.Citations) != 0 || c.ReportedLatencyMS != nil {
				return invalid()
			}
		case "observed":
			if c.Reason != "" {
				return invalid()
			}
		default:
			return invalid()
		}
		results := map[string]bool{}
		for _, v := range c.RetrievedEvidenceIDs {
			if !evidence[v] || results[v] {
				return invalid()
			}
			results[v] = true
		}
		type citationKey struct {
			Start, End             int
			Evidence               string
			SourceStart, SourceEnd int
		}
		citations := map[citationKey]bool{}
		runes := utf8.RuneCountInString(c.Answer)
		for _, v := range c.Citations {
			if v.AnswerStart < 0 || v.AnswerEnd <= v.AnswerStart || v.AnswerEnd > runes || !evidence[v.EvidenceID] || (v.Support != "unreviewed" && v.Support != "supported" && v.Support != "unsupported") {
				return invalid()
			}
			key := citationKey{Start: v.AnswerStart, End: v.AnswerEnd, Evidence: v.EvidenceID}
			if (c.GeneratedAnswer == nil) != (v.Source == nil) {
				return invalid()
			}
			if v.Source != nil {
				if v.Source.Start < 0 || v.Source.End <= v.Source.Start || v.Source.End-v.Source.Start != utf8.RuneCountInString(v.Source.Quote) {
					return invalid()
				}
				key.SourceStart, key.SourceEnd = v.Source.Start, v.Source.End
			}
			if citations[key] {
				return invalid()
			}
			citations[key] = true
		}
	}
	return nil
}
