package careerinterview

import (
	"github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"time"
)

func memoryID(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u != uuid.Nil && u.String() == s
}
func memoryEvidence(values []types.CareerMemorySourceEvidence) bool {
	refs := make([]types.CareerMemorySourceRef, 0, len(values))
	for _, v := range values {
		expected := ""
		switch v.Source.Kind {
		case "match_requirement":
			expected = "requirement_evidence"
		case "interview_review_dimension":
			expected = "subjective_feedback"
		case "roadmap_checkin":
			expected = "self_reported"
		}
		if expected == "" || v.Classification != expected {
			return false
		}
		refs = append(refs, v.Source)
	}
	return careermemory.ValidateSources(refs) == nil
}
func memoryIDs(values []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if !memoryID(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// Recall deadlines are immutable grant metadata here, not a wall-clock check.
// Repository admission must recheck the live grant on every use; historical
// readonly values remain structurally valid after time has advanced.
func validRecallGrant(v types.CareerInterviewRecallContext) bool {
	_, offset := v.UseUntil.Zone()
	return memoryID(v.QueryID) && memoryID(v.ProjectionID) && v.Purpose == "interview_practice" && !v.UseUntil.IsZero() && offset == 0 && v.UseUntil.Year() >= 1 && v.UseUntil.Year() <= 9999
}

// Optional nil remains structurally compatible with old frozen disclosures.
// New-use authorization is separate and rejects storage-only policies upstream.
func validInterviewUsagePolicy(policy *types.CareerMemoryUsagePolicy) bool {
	if policy == nil {
		return true
	}
	if careermemory.ValidateUsagePolicy(policy) != nil {
		return false
	}
	for _, purpose := range policy.Purposes {
		if purpose == "interview_practice" {
			return true
		}
	}
	return false
}

type memoryRecallPin struct {
	MemoryID string
	Revision int64
	UseUntil time.Time
}

func bindRecallGrant(seen map[string]memoryRecallPin, v types.CareerInterviewRecallContext, memory string, revision int64) bool {
	if !validRecallGrant(v) {
		return false
	}
	if old, exists := seen[v.ProjectionID]; exists {
		return old.MemoryID == memory && old.Revision == revision && old.UseUntil.Equal(v.UseUntil)
	}
	seen[v.ProjectionID] = memoryRecallPin{memory, revision, v.UseUntil}
	return true
}

// Validates only a server-built bounded context, never ownership/eligibility.
// Memory and recall IDs do not enter sourceRefs or answerRefs lookup tables.
func validMemoryContext(in types.CareerInterviewInput) bool {
	c := in.MemoryContext
	if c == nil {
		return true
	}
	if c.ProtocolVersion != types.CareerMemoryContextProtocolVersion || len(c.Selected) > types.CareerMemoryContextMaxSelected || len(c.Historical) > types.CareerMemoryContextMaxHistoryItems || len(c.Selected)+len(c.Historical) == 0 {
		return false
	}
	if in.Operation == types.CareerInterviewReviewOperation && len(c.Selected) > 0 {
		return false
	}
	messageIDs := map[string]bool{}
	for _, m := range in.Transcript {
		if m.Role == "assistant" {
			messageIDs[m.ID] = true
		}
	}
	selected := map[string]bool{}
	selectedProjections := map[string]bool{}
	recallPins := map[string]memoryRecallPin{}
	recallCount := 0
	for _, v := range c.Selected {
		if !validInterviewUsagePolicy(v.UsagePolicy) || !memoryID(v.MemoryID) || selected[v.MemoryID] || v.Revision < 2 || v.Revision > types.CareerMemoryMaxRevisions || careermemory.ValidateContent(types.CareerMemoryContent{Kind: v.Kind, Content: v.Content}) != nil || !memoryEvidence(v.SourceEvidence) {
			return false
		}
		if v.Recall != nil {
			if selectedProjections[v.Recall.ProjectionID] || !bindRecallGrant(recallPins, *v.Recall, v.MemoryID, v.Revision) {
				return false
			}
			selectedProjections[v.Recall.ProjectionID] = true
			recallCount++
		}
		selected[v.MemoryID] = true
	}
	type pin struct {
		ID  string
		Rev int64
	}
	history := map[pin]bool{}
	for _, v := range c.Historical {
		key := pin{v.MemoryID, v.PinnedRevision}
		if !validInterviewUsagePolicy(v.UsagePolicy) || !memoryID(v.MemoryID) || history[key] || v.PinnedRevision < 2 || v.PinnedRevision > types.CareerMemoryMaxRevisions || v.CurrentRevision < v.PinnedRevision || v.CurrentRevision > types.CareerMemoryMaxRevisions || (v.CurrentStatus != types.CareerMemoryPending && v.CurrentStatus != types.CareerMemoryConfirmed) || !memoryEvidence(v.SourceEvidence) || len(v.PublishedRunIDs) == 0 || len(v.PublishedRunIDs) > types.CareerInterviewGenerationMaxRuns || len(v.MessageIDs) > 2*types.CareerInterviewMaxQuestions || !memoryIDs(v.PublishedRunIDs) || !memoryIDs(v.MessageIDs) {
			return false
		}
		if len(v.RecallGrants) > types.CareerInterviewGenerationMaxRuns {
			return false
		}
		grants := map[[2]string]bool{}
		for _, grant := range v.RecallGrants {
			identity := [2]string{grant.QueryID, grant.ProjectionID}
			if grants[identity] || !bindRecallGrant(recallPins, grant, v.MemoryID, v.PinnedRevision) {
				return false
			}
			grants[identity] = true
			recallCount++
			if recallCount > types.CareerMemoryContextMaxGraphEdges {
				return false
			}
		}
		for _, messageID := range v.MessageIDs {
			if !messageIDs[messageID] {
				return false
			}
		}
		changed := v.CurrentRevision != v.PinnedRevision || v.CurrentStatus != types.CareerMemoryConfirmed || v.SourceState.Changed || v.SourceState.MatchChanged || v.SourceState.InterviewSourceChanged || v.SourceState.RoadmapChanged || v.SourceState.CheckinRevoked
		if changed && !v.Changed {
			return false
		}
		history[key] = true
	}
	return true
}
