package repository

import (
	"encoding/json"
	"reflect"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func roadmapRefHash(ref types.CareerRoadmapSourceRef) string {
	b, _ := json.Marshal(ref)
	return structureDigest(string(b))
}
func roadmapRefs(content types.CareerRoadmapPlanContent) []types.CareerRoadmapSourceRef {
	out := []types.CareerRoadmapSourceRef{}
	seen := map[string]bool{}
	groups := [][]types.CareerRoadmapSourceRef{}
	if content.GenerationSeed != nil {
		groups = append(groups, content.GenerationSeed.SourceRefs)
	}
	for _, task := range content.Tasks {
		groups = append(groups, task.SourceRefs)
	}
	for _, refs := range groups {
		for _, ref := range refs {
			hash := roadmapRefHash(ref)
			if !seen[hash] {
				out = append(out, ref)
				seen[hash] = true
			}
		}
	}
	return out
}
func roadmapResolve(tx *gorm.DB, s types.CareerScope, ref types.CareerRoadmapSourceRef) (*types.CareerMatchBasis, *types.CareerRoadmapSourceLink, types.CareerRoadmapSourceState, error) {
	state := types.CareerRoadmapSourceState{}
	link := &types.CareerRoadmapSourceLink{TenantID: s.TenantID, SubjectID: s.SubjectID, Ref: ref, RefHash: roadmapRefHash(ref)}
	switch ref.Kind {
	case "match_requirement":
		row, e := matchFind(tx, s, ref.ReportID)
		if e != nil {
			return nil, nil, state, e
		}
		report, e := matchRead(tx, s, row, ref.Revision)
		if e != nil {
			return nil, nil, state, e
		}
		found := false
		for _, a := range report.Assessments {
			if a.RequirementID == ref.RequirementID {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, state, types.ErrCareerNotFound
		}
		link.ReportID = &ref.ReportID
		link.ReportRevision = &ref.Revision
		state.MatchChanged = report.Revision != row.CurrentRevision || report.ReviewState.ResumeChanged || report.ReviewState.JobChanged
		state.Changed = state.MatchChanged
		return &report.Basis, link, state, nil
	case "interview_review_dimension":
		run, e := igFind(tx, s, ref.RunID)
		if e != nil {
			return nil, nil, state, e
		}
		if run.Status != "succeeded" || run.Operation != "review" {
			return nil, nil, state, types.ErrCareerNotFound
		}
		session, prepared, e := igSource(tx, run, false)
		if e != nil {
			return nil, nil, state, e
		}
		var output types.CareerInterviewGenerationOutput
		if e = documentScope(tx, s).Where("run_id=?", run.ID).Take(&output).Error; e != nil {
			return nil, nil, state, structureNotFound(e)
		}
		if output.Review == nil || output.Question != nil {
			return nil, nil, state, types.ErrCareerConflict
		}
		raw, e := json.Marshal(output.Review)
		if e != nil {
			return nil, nil, state, types.ErrCareerConflict
		}
		review, e := prepared.ParseReview(raw)
		if e != nil {
			return nil, nil, state, types.ErrCareerConflict
		}
		found := false
		for _, d := range review.Dimensions {
			if d.ID == ref.DimensionID {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, state, types.ErrCareerNotFound
		}
		for _, pin := range []types.CareerMatchPin{session.Basis.Resume, session.Basis.Job} {
			set, e := structureFind(tx, s, pin.StructureID)
			if e != nil {
				return nil, nil, state, e
			}
			if set.CurrentRevision != pin.Revision {
				state.InterviewSourceChanged = true
			}
		}
		state.Changed = state.InterviewSourceChanged
		link.RunID = &run.ID
		link.SessionID = &session.ID
		return &session.Basis, link, state, nil
	default:
		return nil, nil, state, types.ErrCareerRoadmapInvalid
	}
}
func roadmapSources(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapRecord) (types.CareerRoadmapSourceState, error) {
	state := types.CareerRoadmapSourceState{}
	var links []types.CareerRoadmapSourceLink
	if e := documentScope(tx, s).Where("roadmap_id=?", row.ID).Find(&links).Error; e != nil {
		return state, e
	}
	if (row.Basis == nil) != (len(links) == 0) {
		return state, types.ErrCareerConflict
	}
	for _, stored := range links {
		basis, link, live, e := roadmapResolve(tx, s, stored.Ref)
		if e != nil {
			return state, e
		}
		if !reflect.DeepEqual(row.Basis, basis) || stored.RefHash != link.RefHash || !reflect.DeepEqual(stored.ReportID, link.ReportID) || !reflect.DeepEqual(stored.ReportRevision, link.ReportRevision) || !reflect.DeepEqual(stored.RunID, link.RunID) || !reflect.DeepEqual(stored.SessionID, link.SessionID) {
			return state, types.ErrCareerConflict
		}
		state.MatchChanged = state.MatchChanged || live.MatchChanged
		state.InterviewSourceChanged = state.InterviewSourceChanged || live.InterviewSourceChanged
	}
	// Seed scope is immutable. Use the latest stored marker and every retained
	// link, rather than a selected historical snapshot's reduced task refs.
	var seeded bool
	if e := documentScope(tx, s).Model(&types.CareerRoadmapSnapshotRecord{}).Where("roadmap_id=? AND revision=?", row.ID, row.CurrentRevision).Select("content->'generation_seed' IS NOT NULL AND content->'generation_seed'<>'null'::jsonb").Scan(&seeded).Error; e != nil {
		return state, e
	}
	if seeded {
		fresh, e := roadmapBasisCurrent(tx, s, row.Basis)
		if e != nil {
			return state, e
		}
		if !fresh {
			for _, link := range links {
				state.MatchChanged = state.MatchChanged || link.ReportID != nil
				state.InterviewSourceChanged = state.InterviewSourceChanged || link.RunID != nil
			}
		}
	}
	state.Changed = state.MatchChanged || state.InterviewSourceChanged
	return state, nil
}
func roadmapAttach(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapRecord, content types.CareerRoadmapPlanContent, creating bool) error {
	refs := roadmapRefs(content)
	newHashes := map[string]bool{}
	links := []types.CareerRoadmapSourceLink{}
	for _, ref := range refs {
		basis, link, state, e := roadmapResolve(tx, s, ref)
		if e != nil {
			return e
		}
		// Initial targets must bind current, confirmed source evidence before any
		// task exists. Legacy manual plans keep their historical-read behavior.
		if creating && content.GenerationSeed != nil {
			fresh, e := roadmapBasisCurrent(tx, s, basis)
			if e != nil {
				return e
			}
			if state.Changed || !fresh {
				return types.ErrCareerConflict
			}
			if _, e = roadmapEvidence(tx, s, ref); e != nil {
				return e
			}
		}
		if row.Basis == nil {
			if !creating {
				return types.ErrCareerConflict
			}
			row.Basis = basis
			row.ResumeStructureID = &basis.Resume.StructureID
			row.ResumeRevision = &basis.Resume.Revision
			row.JobStructureID = &basis.Job.StructureID
			row.JobRevision = &basis.Job.Revision
		} else if !reflect.DeepEqual(row.Basis, basis) {
			return types.ErrCareerConflict
		}
		link.RoadmapID = row.ID
		newHashes[link.RefHash] = true
		links = append(links, *link)
	}
	if !creating {
		var existing []types.CareerRoadmapSourceLink
		if e := documentScope(tx, s).Where("roadmap_id=?", row.ID).Find(&existing).Error; e != nil {
			return e
		}
		for _, old := range existing {
			// Removing an unfinished task may remove its current reference, but
			// historical dependency links remain permanently attached to this plan.
			delete(newHashes, old.RefHash)
		}
	}
	// Creation calls this once to derive pins before root insert and then persists links separately.
	if creating {
		return nil
	}
	for _, link := range links {
		if newHashes[link.RefHash] {
			if e := tx.Create(&link).Error; e != nil {
				return e
			}
		}
	}
	// A new historical source can close R -> S -> M -> R after a prior
	// memory publication. Complete-only cycle checks are not sufficient.
	if _, _, e := careerGraphWalk(tx, s, []careerGraphNode{{Kind: "roadmap", ID: row.ID}}, false, false); e != nil {
		return e
	}
	return nil
}

// The same server-built evidence admits an initial source seed and discloses
// model input. Client task/seed text cannot substitute for the private source.
func roadmapEvidence(tx *gorm.DB, s types.CareerScope, ref types.CareerRoadmapSourceRef) (*types.CareerRoadmapGenerationEvidence, error) {
	var selected any
	switch ref.Kind {
	case "match_requirement":
		reportRow, e := matchFind(tx, s, ref.ReportID)
		if e != nil {
			return nil, e
		}
		report, e := matchRead(tx, s, reportRow, ref.Revision)
		if e != nil {
			return nil, e
		}
		set, e := structureFind(tx, s, report.Basis.Job.StructureID)
		if e != nil {
			return nil, e
		}
		job, e := structureRead(tx, s, set, report.Basis.Job.Revision)
		if e != nil {
			return nil, e
		}
		var claim *types.CareerStructureClaim
		var assessment *types.CareerMatchAssessment
		for i := range job.Claims {
			if job.Claims[i].ID == ref.RequirementID && job.Claims[i].Status == "confirmed" {
				claim = &job.Claims[i]
			}
		}
		for i := range report.Assessments {
			if report.Assessments[i].RequirementID == ref.RequirementID {
				assessment = &report.Assessments[i]
			}
		}
		if claim == nil || assessment == nil {
			return nil, types.ErrCareerConflict
		}
		selected = struct {
			Kind        string                       `json:"kind"`
			Requirement *types.CareerStructureClaim  `json:"confirmed_requirement"`
			Assessment  *types.CareerMatchAssessment `json:"selected_match_assessment"`
		}{"untrusted_selected_match_evidence", claim, assessment}
	case "interview_review_dimension":
		run, e := igFind(tx, s, ref.RunID)
		if e != nil {
			return nil, e
		}
		_, prepared, e := igSource(tx, run, false)
		if e != nil {
			return nil, e
		}
		var out types.CareerInterviewGenerationOutput
		if e = documentScope(tx, s).Where("run_id=?", run.ID).Take(&out).Error; e != nil {
			return nil, e
		}
		raw, e := json.Marshal(out.Review)
		if e != nil {
			return nil, e
		}
		review, e := prepared.ParseReview(raw)
		if e != nil {
			return nil, e
		}
		for _, dimension := range review.Dimensions {
			if dimension.ID == ref.DimensionID {
				selected = struct {
					Kind      string `json:"kind"`
					Dimension any    `json:"dimension"`
				}{"untrusted_model_subjective_interview_feedback_not_verified_skill", dimension}
				break
			}
		}
		if selected == nil {
			return nil, types.ErrCareerConflict
		}
	default:
		return nil, types.ErrCareerRoadmapInvalid
	}
	b, e := json.Marshal(selected)
	if e != nil {
		return nil, e
	}
	return &types.CareerRoadmapGenerationEvidence{Ref: ref, Text: string(b)}, nil
}

func roadmapInitialSourcesCurrent(tx *gorm.DB, s types.CareerScope, content types.CareerRoadmapPlanContent) error {
	for _, ref := range roadmapRefs(content) {
		basis, _, state, e := roadmapResolve(tx, s, ref)
		if e != nil {
			return e
		}
		fresh, e := roadmapBasisCurrent(tx, s, basis)
		if e != nil {
			return e
		}
		if state.Changed || !fresh {
			return types.ErrCareerConflict
		}
		if _, e = roadmapEvidence(tx, s, ref); e != nil {
			return e
		}
	}
	return nil
}

func roadmapBasisCurrent(tx *gorm.DB, s types.CareerScope, basis *types.CareerMatchBasis) (bool, error) {
	if basis == nil {
		return false, types.ErrCareerConflict
	}
	for _, pin := range []types.CareerMatchPin{basis.Resume, basis.Job} {
		document, e := documentFind(tx, s, pin.Source.DocumentKind, pin.Source.DocumentID, false)
		if e != nil {
			return false, e
		}
		if document.CurrentVersionID != pin.Source.VersionID {
			return false, nil
		}
	}
	return true, nil
}
