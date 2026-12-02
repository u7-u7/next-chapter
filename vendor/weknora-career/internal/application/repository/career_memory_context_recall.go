package repository

import (
	"context"
	"reflect"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type interviewProjectionRecipientKey struct{}

func interviewProjectionContext(ctx context.Context, recipient string) context.Context {
	return context.WithValue(ctx, interviewProjectionRecipientKey{}, recipient)
}
func interviewProjectionRecipient(tx *gorm.DB) string {
	v, _ := tx.Statement.Context.Value(interviewProjectionRecipientKey{}).(string)
	return v
}

type careerInterviewProjectionLink struct {
	IntentID, RunID, SessionID, SubjectID, MemoryID, QueryID, ProjectionID, Purpose string
	TenantID                                                                        uint64
	MemoryRevision                                                                  int64
	UseUntil                                                                        time.Time
	Selected                                                                        bool
}

func (careerInterviewProjectionLink) String() string {
	return "private interview projection lineage [redacted]"
}
func (careerInterviewProjectionLink) GoString() string {
	return "private interview projection lineage [redacted]"
}
func (careerInterviewProjectionLink) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }
func recallGrantKey(v types.CareerInterviewRecallContext) string {
	return v.QueryID + "/" + v.ProjectionID
}
func interviewRecallGrant(tx *gorm.DB, s types.CareerScope, id, projectionID, memoryID string, revision int64) (*types.CareerInterviewRecallContext, error) {
	recipient := interviewProjectionRecipient(tx)
	if !validExtractionDigest(recipient) || !structureID(id) || !structureID(projectionID) {
		return nil, types.ErrCareerMemoryContextChanged
	}
	p, e := projectionFind(tx, s, projectionID)
	if e != nil {
		if projectionDenied(e) {
			return nil, types.ErrCareerMemoryContextChanged
		}
		return nil, e
	}
	if p.Purpose != "interview_practice" || p.RecipientDigest != recipient || p.MemoryID != memoryID || p.MemoryRevision != revision || p.ReadyAt == nil {
		return nil, types.ErrCareerMemoryContextChanged
	}
	now, e := projectionNow(tx)
	if e != nil {
		return nil, e
	}
	memory, e := projectionCanonical(tx, p, recipient, now)
	if e != nil {
		if projectionDenied(e) {
			return nil, types.ErrCareerMemoryContextChanged
		}
		return nil, e
	}
	if memory == nil {
		return nil, types.ErrCareerMemoryContextChanged
	}
	return &types.CareerInterviewRecallContext{QueryID: id, ProjectionID: projectionID, Purpose: p.Purpose, UseUntil: p.UseUntil.UTC()}, nil
}
func interviewRecallSelection(tx *gorm.DB, s types.CareerScope, v types.CareerInterviewMemorySelection, fresh bool) (*types.CareerInterviewRecallContext, error) {
	if v.Recall == nil {
		return nil, nil
	}
	grant, e := interviewRecallGrant(tx, s, v.Recall.QueryID, v.Recall.ProjectionID, v.MemoryID, v.ExpectedRevision)
	if e != nil {
		return nil, e
	}
	if !fresh {
		return grant, nil
	}
	query, selected, e := recallAccess(tx, s, v.Recall.QueryID, interviewProjectionRecipient(tx))
	if e != nil {
		if projectionDenied(e) {
			return nil, types.ErrCareerMemoryContextChanged
		}
		return nil, e
	}
	if query == nil || query.Status != "succeeded" || query.Purpose != "interview_practice" {
		return nil, types.ErrCareerMemoryContextChanged
	}
	found := false
	for _, hit := range query.Candidates {
		if hit.ProjectionID == v.Recall.ProjectionID {
			found = true
		}
	}
	if !found {
		return nil, types.ErrCareerMemoryContextChanged
	}
	for _, memory := range selected {
		if memory.ProjectionID == v.Recall.ProjectionID && memory.MemoryID == v.MemoryID && memory.MemoryRevision == v.ExpectedRevision {
			return grant, nil
		}
	}
	return nil, types.ErrCareerMemoryContextChanged
}
func interviewRecallHistory(tx *gorm.DB, s types.CareerScope, session string, c *types.CareerInterviewMemoryContext) error {
	var links []careerInterviewProjectionLink
	if e := documentScope(tx, s).Table("career_interview_session_projection_links").Where("session_id=?", session).Order("memory_id,memory_revision,query_id,projection_id,run_id").Limit(types.CareerMemoryContextMaxGraphEdges + 1).Find(&links).Error; e != nil {
		return e
	}
	if len(links) > types.CareerMemoryContextMaxGraphEdges {
		return types.ErrCareerMemoryContextLimit
	}
	for _, link := range links {
		grant, e := interviewRecallGrant(tx, s, link.QueryID, link.ProjectionID, link.MemoryID, link.MemoryRevision)
		if e != nil {
			return e
		}
		if grant.Purpose != link.Purpose || !grant.UseUntil.Equal(link.UseUntil) {
			return types.ErrCareerMemoryContextChanged
		}
		found := false
		for i := range c.Historical {
			h := &c.Historical[i]
			if h.MemoryID != link.MemoryID || h.PinnedRevision != link.MemoryRevision {
				continue
			}
			found = true
			duplicate := false
			for _, old := range h.RecallGrants {
				if recallGrantKey(old) == recallGrantKey(*grant) {
					duplicate = true
				}
			}
			if !duplicate {
				h.RecallGrants = append(h.RecallGrants, *grant)
				sort.Slice(h.RecallGrants, func(i, j int) bool { return recallGrantKey(h.RecallGrants[i]) < recallGrantKey(h.RecallGrants[j]) })
			}
			if len(h.RecallGrants) > types.CareerInterviewGenerationMaxRuns {
				return types.ErrCareerMemoryContextLimit
			}
		}
		if !found {
			return types.ErrCareerConflict
		}
	}
	return nil
}
func interviewProjectionPins(c *types.CareerInterviewMemoryContext) []careerInterviewProjectionLink {
	pins := []careerInterviewProjectionLink{}
	if c == nil {
		return pins
	}
	add := func(memory string, rev int64, g types.CareerInterviewRecallContext, selected bool) {
		for i := range pins {
			p := &pins[i]
			if p.MemoryID == memory && p.MemoryRevision == rev && p.QueryID == g.QueryID && p.ProjectionID == g.ProjectionID {
				p.Selected = p.Selected || selected
				return
			}
		}
		pins = append(pins, careerInterviewProjectionLink{MemoryID: memory, MemoryRevision: rev, QueryID: g.QueryID, ProjectionID: g.ProjectionID, Purpose: g.Purpose, UseUntil: g.UseUntil, Selected: selected})
	}
	for _, m := range c.Selected {
		if m.Recall != nil {
			add(m.MemoryID, m.Revision, *m.Recall, true)
		}
	}
	for _, m := range c.Historical {
		for _, g := range m.RecallGrants {
			add(m.MemoryID, m.PinnedRevision, g, false)
		}
	}
	sort.Slice(pins, func(i, j int) bool {
		a, b := pins[i], pins[j]
		if a.MemoryID != b.MemoryID {
			return a.MemoryID < b.MemoryID
		}
		if a.MemoryRevision != b.MemoryRevision {
			return a.MemoryRevision < b.MemoryRevision
		}
		if a.QueryID != b.QueryID {
			return a.QueryID < b.QueryID
		}
		return a.ProjectionID < b.ProjectionID
	})
	return pins
}
func interviewProjectionPinsMatch(tx *gorm.DB, s types.CareerScope, kind, id string, c *types.CareerInterviewMemoryContext) error {
	pins := interviewProjectionPins(c)
	var stored []careerInterviewProjectionLink
	if e := documentScope(tx, s).Table("career_interview_"+kind+"_projection_links").Where(kind+"_id=?", id).Order("memory_id,memory_revision,query_id,projection_id").Find(&stored).Error; e != nil {
		return e
	}
	if len(stored) != len(pins) {
		return types.ErrCareerConflict
	}
	for i, p := range pins {
		v := stored[i]
		if p.MemoryID != v.MemoryID || p.MemoryRevision != v.MemoryRevision || p.QueryID != v.QueryID || p.ProjectionID != v.ProjectionID || p.Purpose != v.Purpose || !p.UseUntil.Equal(v.UseUntil) || p.Selected != v.Selected {
			return types.ErrCareerConflict
		}
	}
	return nil
}
func storeInterviewProjectionPins(tx *gorm.DB, s types.CareerScope, intent, session string, c *types.CareerInterviewMemoryContext) error {
	pins := interviewProjectionPins(c)
	if len(pins) > types.CareerMemoryContextMaxGraphEdges {
		return types.ErrCareerMemoryContextLimit
	}
	for _, p := range pins {
		if e := tx.Exec("INSERT INTO career_interview_intent_projection_links(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision,query_id,projection_id,purpose,use_until,selected) VALUES(?,?,?,?,?,?,?,?,?,?,?)", intent, session, s.TenantID, s.SubjectID, p.MemoryID, p.MemoryRevision, p.QueryID, p.ProjectionID, p.Purpose, p.UseUntil, p.Selected).Error; e != nil {
			return e
		}
	}
	return nil
}
func copyInterviewProjectionPins(tx *gorm.DB, s types.CareerScope, intent, run string, c *types.CareerInterviewMemoryContext) error {
	if e := interviewProjectionPinsMatch(tx, s, "intent", intent, c); e != nil {
		return e
	}
	if e := tx.Exec("INSERT INTO career_interview_run_projection_links(run_id,session_id,tenant_id,subject_id,memory_id,memory_revision,query_id,projection_id,purpose,use_until,selected) SELECT ?,session_id,tenant_id,subject_id,memory_id,memory_revision,query_id,projection_id,purpose,use_until,selected FROM career_interview_intent_projection_links WHERE intent_id=? AND tenant_id=? AND subject_id=?", run, intent, s.TenantID, s.SubjectID).Error; e != nil {
		return e
	}
	return interviewProjectionPinsMatch(tx, s, "run", run, c)
}
func publishInterviewProjectionPins(tx *gorm.DB, s types.CareerScope, run string, c *types.CareerInterviewMemoryContext) error {
	if e := interviewProjectionPinsMatch(tx, s, "run", run, c); e != nil {
		return e
	}
	return tx.Exec("INSERT INTO career_interview_session_projection_links(session_id,tenant_id,subject_id,memory_id,memory_revision,run_id,query_id,projection_id,purpose,use_until,selected) SELECT session_id,tenant_id,subject_id,memory_id,memory_revision,run_id,query_id,projection_id,purpose,use_until,selected FROM career_interview_run_projection_links WHERE run_id=? AND tenant_id=? AND subject_id=?", run, s.TenantID, s.SubjectID).Error
}
func interviewContextDeadline(c *types.CareerInterviewMemoryContext, base time.Time) (time.Time, bool) {
	found := false
	if c != nil {
		for _, m := range c.Selected {
			if m.UsagePolicy != nil {
				found = true
				if m.UsagePolicy.UseUntil.Before(base) {
					base = m.UsagePolicy.UseUntil
				}
			}
		}
		for _, m := range c.Historical {
			if m.UsagePolicy != nil {
				found = true
				if m.UsagePolicy.UseUntil.Before(base) {
					base = m.UsagePolicy.UseUntil
				}
			}
		}
	}
	for _, p := range interviewProjectionPins(c) {
		found = true
		if p.UseUntil.Before(base) {
			base = p.UseUntil
		}
	}
	return base, found
}
func interviewContextClock(tx *gorm.DB, c *types.CareerInterviewMemoryContext, fallback time.Time) (time.Time, error) {
	if _, present := interviewContextDeadline(c, fallback); !present {
		return fallback, nil
	}
	return projectionNow(tx)
}

// Frozen reconstruction never consults the ephemeral query rows. It must still
// exactly match the owner disclosure and all live grant metadata.
func frozenInterviewContext(tx *gorm.DB, s types.CareerScope, session string, c *types.CareerInterviewMemoryContext) (*types.CareerInterviewMemoryContext, error) {
	current, e := careerInterviewMemoryContextMode(tx, s, session, contextSelections(c), false)
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(current, c) {
		return nil, types.ErrCareerMemoryContextChanged
	}
	return current, nil
}
