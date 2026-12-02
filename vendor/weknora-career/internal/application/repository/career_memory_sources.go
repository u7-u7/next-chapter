package repository

import (
	"encoding/json"
	"reflect"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func memoryRefHash(ref types.CareerMemorySourceRef) string {
	b, _ := json.Marshal(ref)
	return structureDigest(string(b))
}
func memoryResolve(tx *gorm.DB, s types.CareerScope, ref types.CareerMemorySourceRef) (*types.CareerMemorySourceLink, types.CareerMemorySourceState, string, error) {
	state := types.CareerMemorySourceState{}
	link := &types.CareerMemorySourceLink{TenantID: s.TenantID, SubjectID: s.SubjectID, Ref: ref, RefHash: memoryRefHash(ref)}
	switch ref.Kind {
	case "match_requirement", "interview_review_dimension":
		// ValidateSources bounds revisions before conversion to the native match int.
		mapped := types.CareerRoadmapSourceRef{Kind: ref.Kind, ReportID: ref.ReportID, Revision: int(ref.Revision), RequirementID: ref.RequirementID, RunID: ref.RunID, DimensionID: ref.DimensionID}
		_, old, live, e := roadmapResolve(tx, s, mapped)
		if e != nil {
			return nil, state, "", e
		}
		link.ReportID = old.ReportID
		link.ReportRevision = old.ReportRevision
		link.RunID = old.RunID
		link.SessionID = old.SessionID
		state.MatchChanged = live.MatchChanged
		state.InterviewSourceChanged = live.InterviewSourceChanged
		state.Changed = live.Changed
		classification := "requirement_evidence"
		if ref.Kind == "interview_review_dimension" {
			classification = "subjective_feedback"
		}
		return link, state, classification, nil
	case "roadmap_checkin":
		row, e := roadmapFind(tx, s, ref.RoadmapID)
		if e != nil {
			return nil, state, "", e
		}
		pinned, e := roadmapRead(tx, s, row, ref.Revision)
		if e != nil {
			return nil, state, "", e
		}
		found := false
		for _, c := range pinned.Checkins {
			if c.ID == ref.CheckinID {
				found = true
				break
			}
		}
		if !found {
			return nil, state, "", types.ErrCareerNotFound
		}
		latest, e := roadmapRead(tx, s, row, 0)
		if e != nil {
			return nil, state, "", e
		}
		state.RoadmapChanged = row.CurrentRevision != ref.Revision
		state.MatchChanged = latest.SourceState.MatchChanged
		state.InterviewSourceChanged = latest.SourceState.InterviewSourceChanged
		for _, r := range latest.Revocations {
			if r.CheckinID == ref.CheckinID {
				state.CheckinRevoked = true
			}
		}
		state.Changed = state.RoadmapChanged || state.CheckinRevoked || state.MatchChanged || state.InterviewSourceChanged
		link.RoadmapID = &ref.RoadmapID
		link.RoadmapRevision = &ref.Revision
		return link, state, "self_reported", nil
	default:
		return nil, state, "", types.ErrCareerMemoryInvalid
	}
}
func memorySources(tx *gorm.DB, s types.CareerScope, row *types.CareerMemoryRecord, refs []types.CareerMemorySourceRef) (types.CareerMemorySourceState, []types.CareerMemorySourceEvidence, error) {
	state := types.CareerMemorySourceState{}
	evidence := []types.CareerMemorySourceEvidence{}
	var links []types.CareerMemorySourceLink
	if e := documentScope(tx, s).Where("memory_id=?", row.ID).Find(&links).Error; e != nil {
		return state, nil, e
	}
	if len(links) != len(refs) {
		return state, nil, types.ErrCareerConflict
	}
	byHash := map[string]types.CareerMemorySourceLink{}
	for _, v := range links {
		byHash[v.RefHash] = v
	}
	for _, ref := range refs {
		expected, live, classification, e := memoryResolve(tx, s, ref)
		if e != nil {
			return state, nil, e
		}
		old, ok := byHash[expected.RefHash]
		if !ok {
			return state, nil, types.ErrCareerConflict
		}
		expected.MemoryID = row.ID
		if !reflect.DeepEqual(old, *expected) {
			return state, nil, types.ErrCareerConflict
		}
		state.MatchChanged = state.MatchChanged || live.MatchChanged
		state.InterviewSourceChanged = state.InterviewSourceChanged || live.InterviewSourceChanged
		state.RoadmapChanged = state.RoadmapChanged || live.RoadmapChanged
		state.CheckinRevoked = state.CheckinRevoked || live.CheckinRevoked
		state.Changed = state.Changed || live.Changed
		evidence = append(evidence, types.CareerMemorySourceEvidence{Source: ref, Classification: classification})
	}
	return state, evidence, nil
}
