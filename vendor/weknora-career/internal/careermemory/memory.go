// Package careermemory contains pure rules for private manual memory candidates.
// It never calls native MemoryService, embeds, recalls, fetches or grants access.
package careermemory

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// Deliberately narrow, high-confidence credential syntax. This is NOT exhaustive
// secret detection. Do not reject ordinary career/contact information, opaque
// business identifiers, or discussions of cryptography because they are private.
// In contrast to native RedactSensitive, no ID/phone/card/long-string heuristic is
// used and no replacement, whitespace collapsing or truncation ever happens.
var credentials = []*regexp.Regexp{
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{16,}`),
	regexp.MustCompile(`\bsk_(live|test)_[A-Za-z0-9]{16,}`),
	regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9\-]{10,}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`(?i)\b(password|passwd|pwd|api[_\- ]?key|access[_\- ]?key)\b\s*[:=＝：]\s*[^\s，。、；：！？,;]+`),
	regexp.MustCompile(`(密码|口令|密钥|秘钥)\s*[:=＝：]\s*[^\s，。、；：！？,;]+`),
}

func id(s string) bool { u, e := uuid.Parse(s); return e == nil && u != uuid.Nil && u.String() == s }
func budget(v interface{}, max int) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return types.ErrCareerMemoryInvalid
	}
	if len(raw) > max {
		return types.ErrCareerMemoryLimit
	}
	return nil
}
func kind(k string) bool {
	return k == types.MemoryKindProfile || k == types.MemoryKindPreference || k == types.MemoryKindFact || k == types.MemoryKindTask
}

// ValidateContent rejects, rather than silently rewriting, invalid input. Kind
// is a user's label; "fact" is not a certification of objective correctness.
func ValidateContent(c types.CareerMemoryContent) error {
	if !kind(c.Kind) || !types.InterviewTextValid(c.Content, types.CareerMemoryMaxContentRunes, false) {
		return types.ErrCareerMemoryInvalid
	}
	for _, p := range credentials {
		if p.MatchString(c.Content) {
			return types.ErrCareerMemoryInvalid
		}
	}
	return budget(c, types.CareerMemoryMaxRequestBytes)
}
func ValidateSources(refs []types.CareerMemorySourceRef) error {
	if len(refs) > types.CareerMemoryMaxSources {
		return types.ErrCareerMemoryLimit
	}
	seen := map[types.CareerMemorySourceRef]bool{}
	for _, r := range refs {
		if seen[r] {
			return types.ErrCareerMemoryInvalid
		}
		seen[r] = true
		switch r.Kind {
		case "match_requirement":
			if !id(r.ReportID) || r.Revision < 1 || r.Revision > types.CareerMatchMaxRevisions || !id(r.RequirementID) || r.RunID != "" || r.DimensionID != "" || r.RoadmapID != "" || r.CheckinID != "" {
				return types.ErrCareerMemoryInvalid
			}
		case "interview_review_dimension":
			if !id(r.RunID) || r.ReportID != "" || r.Revision != 0 || r.RequirementID != "" || r.RoadmapID != "" || r.CheckinID != "" {
				return types.ErrCareerMemoryInvalid
			}
			switch r.DimensionID {
			case "relevance", "reasoning", "evidence_specificity", "communication":
			default:
				return types.ErrCareerMemoryInvalid
			}
		case "roadmap_checkin":
			if !id(r.RoadmapID) || r.Revision < 1 || r.Revision > types.CareerRoadmapMaxRevisions || !id(r.CheckinID) || r.ReportID != "" || r.RequirementID != "" || r.RunID != "" || r.DimensionID != "" {
				return types.ErrCareerMemoryInvalid
			}
		default:
			return types.ErrCareerMemoryInvalid
		}
	}
	return budget(refs, types.CareerMemoryMaxRequestBytes)
}
func ValidateCandidate(content types.CareerMemoryContent, refs []types.CareerMemorySourceRef) error {
	if e := ValidateContent(content); e != nil {
		return e
	}
	if e := ValidateSources(refs); e != nil {
		return e
	}
	return budget(struct {
		Content types.CareerMemoryContent
		Sources []types.CareerMemorySourceRef
	}{content, refs}, types.CareerMemoryMaxRequestBytes)
}

// ValidateUsagePolicy checks immutable shape only. A structurally valid expired
// policy may remain in readonly history; live use must separately call CanUse.
func ValidateUsagePolicy(policy *types.CareerMemoryUsagePolicy) error {
	if policy == nil || len(policy.Purposes) < 1 || len(policy.Purposes) > 3 || !validTime(policy.UseUntil) {
		return types.ErrCareerMemoryInvalid
	}
	_, offset := policy.UseUntil.Zone()
	if offset != 0 {
		return types.ErrCareerMemoryInvalid
	}
	seen := map[string]bool{}
	for _, purpose := range policy.Purposes {
		if seen[purpose] || (purpose != "interview_practice" && purpose != "learning_plan" && purpose != "career_coaching") {
			return types.ErrCareerMemoryInvalid
		}
		seen[purpose] = true
	}
	return nil
}
func copyUsagePolicy(policy *types.CareerMemoryUsagePolicy) *types.CareerMemoryUsagePolicy {
	if policy == nil {
		return nil
	}
	return &types.CareerMemoryUsagePolicy{Purposes: append([]string(nil), policy.Purposes...), UseUntil: policy.UseUntil.UTC()}
}

// CanUse is a native policy gate, never current-row/source/owner admission or
// permission to transmit data. Repository callers supply the current revision.
func CanUse(snapshot *types.CareerMemorySnapshot, purpose string, now time.Time) error {
	if e := ValidateSnapshot(snapshot); e != nil {
		return e
	}
	if !validTime(now) || snapshot.Status != types.CareerMemoryConfirmed || snapshot.UsagePolicy == nil {
		return types.ErrCareerMemoryContextChanged
	}
	allowed := false
	for _, candidate := range snapshot.UsagePolicy.Purposes {
		if purpose == candidate {
			allowed = true
		}
	}
	if !allowed || !now.Before(snapshot.UsagePolicy.UseUntil) {
		return types.ErrCareerMemoryContextChanged
	}
	return nil
}

// ValidateSnapshot checks only local consistency. Even a valid confirmed historical
// snapshot supplies NO current authorization or provider/context eligibility.
func ValidateSnapshot(s *types.CareerMemorySnapshot) error {
	if s == nil || !id(s.ID) || s.Revision < 1 || s.Revision > types.CareerMemoryMaxRevisions || s.Origin != types.CareerMemoryOrigin {
		return types.ErrCareerMemoryInvalid
	}
	if e := ValidateCandidate(s.CareerMemoryContent, s.SourceRefs); e != nil {
		return e
	}
	switch s.Status {
	case types.CareerMemoryPending:
		if s.ConfirmedRevision != nil || s.UsagePolicy != nil {
			return types.ErrCareerMemoryInvalid
		}
	case types.CareerMemoryConfirmed:
		if s.Revision < 2 || s.ConfirmedRevision == nil || *s.ConfirmedRevision != s.Revision {
			return types.ErrCareerMemoryInvalid
		}
	default:
		return types.ErrCareerMemoryInvalid
	}
	if s.UsagePolicy != nil {
		if e := ValidateUsagePolicy(s.UsagePolicy); e != nil {
			return e
		}
	}
	if !validTime(s.CreatedAt) || !validTime(s.UpdatedAt) || s.UpdatedAt.Before(s.CreatedAt) {
		return types.ErrCareerMemoryInvalid
	}
	if s.UsagePolicy != nil && (!s.UsagePolicy.UseUntil.After(s.UpdatedAt) || s.UsagePolicy.UseUntil.After(s.UpdatedAt.Add(720*time.Hour))) {
		return types.ErrCareerMemoryInvalid
	}
	return budget(s, types.CareerMemoryMaxSnapshotBytes)
}
func validTime(t time.Time) bool { return !t.IsZero() && t.Year() >= 1 && t.Year() <= 9999 }
func next(current *types.CareerMemorySnapshot, expected int64, now time.Time) (*types.CareerMemorySnapshot, error) {
	if e := ValidateSnapshot(current); e != nil {
		return nil, e
	}
	if expected != current.Revision {
		return nil, types.ErrCareerConflict
	}
	if current.Revision >= types.CareerMemoryMaxRevisions {
		return nil, types.ErrCareerMemoryLimit
	}
	if !validTime(now) || now.Before(current.UpdatedAt) {
		return nil, types.ErrCareerMemoryInvalid
	}
	out := *current
	out.SourceRefs = append([]types.CareerMemorySourceRef{}, current.SourceRefs...)
	out.UsagePolicy = copyUsagePolicy(current.UsagePolicy)
	if current.ConfirmedRevision != nil {
		v := *current.ConfirmedRevision
		out.ConfirmedRevision = &v
	}
	out.Revision++
	out.UpdatedAt = now.UTC()
	return &out, nil
}

// Edit always clears confirmation, including exact-text edits. Sources cannot be
// changed through this command. Repository must authorize/replay its receipt first.
func Edit(current *types.CareerMemorySnapshot, content types.CareerMemoryContent, expectedRevision int64, now time.Time) (*types.CareerMemorySnapshot, error) {
	if e := ValidateContent(content); e != nil {
		return nil, e
	}
	out, e := next(current, expectedRevision, now)
	if e != nil {
		return nil, e
	}
	out.CareerMemoryContent = content
	out.Status = types.CareerMemoryPending
	out.ConfirmedRevision = nil
	out.UsagePolicy = nil
	if e = ValidateSnapshot(out); e != nil {
		return nil, e
	}
	return out, nil
}

// Confirm requires the exact currently shown revision and explicit consent. It
// does not mean source claims are objective or that any model can use this memory.
func Confirm(current *types.CareerMemorySnapshot, expectedRevision int64, explicitConfirm bool, now time.Time) (*types.CareerMemorySnapshot, error) {
	return ConfirmWithPolicy(current, expectedRevision, explicitConfirm, nil, now)
}

// ConfirmWithPolicy records the policy selected alongside existing explicit
// memory confirmation. Nil deliberately confirms storage only; no legacy grant
// is inferred. Policy consent does not replace model/query/projection consent.
func ConfirmWithPolicy(current *types.CareerMemorySnapshot, expectedRevision int64, explicitConfirm bool, policy *types.CareerMemoryUsagePolicy, now time.Time) (*types.CareerMemorySnapshot, error) {
	if !explicitConfirm {
		return nil, types.ErrCareerMemoryInvalid
	}
	if e := ValidateSnapshot(current); e != nil {
		return nil, e
	}
	if current.Status != types.CareerMemoryPending {
		return nil, types.ErrCareerConflict
	}
	out, e := next(current, expectedRevision, now)
	if e != nil {
		return nil, e
	}
	if policy != nil {
		if e = ValidateUsagePolicy(policy); e != nil {
			return nil, e
		}
		if !policy.UseUntil.After(now) || policy.UseUntil.After(now.Add(720*time.Hour)) {
			return nil, types.ErrCareerMemoryInvalid
		}
	}
	out.UsagePolicy = copyUsagePolicy(policy)
	out.Status = types.CareerMemoryConfirmed
	revision := out.Revision
	out.ConfirmedRevision = &revision
	if e = ValidateSnapshot(out); e != nil {
		return nil, e
	}
	return out, nil
}
