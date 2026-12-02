package careerroadmap

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func clone(s *types.CareerRoadmapSnapshot) (*types.CareerRoadmapSnapshot, error) {
	b, e := json.Marshal(s)
	if e != nil {
		return nil, e
	}
	var out types.CareerRoadmapSnapshot
	e = json.Unmarshal(b, &out)
	return &out, e
}
func eventTime(t time.Time) bool { return !t.IsZero() && t.Year() >= 1 && t.Year() <= 9999 }

// activeCompletions reconstructs state from immutable events, never trusts a UI
// completion bit. Removed unfinished tasks may still have revoked/progress history.
func activeCompletions(s *types.CareerRoadmapSnapshot) (map[string]types.CareerRoadmapCheckin, error) {
	// A zero-task seed is a goal draft, never progress left behind by removed work.
	if len(s.Tasks) == 0 && (len(s.Checkins) > 0 || len(s.Revocations) > 0 || len(s.TaskProgress) > 0) {
		return nil, invalid("initial_draft_progress")
	}
	if len(s.Checkins) > types.CareerRoadmapMaxCheckins || len(s.Revocations) > types.CareerRoadmapMaxRevocations {
		return nil, types.ErrCareerRoadmapLimit
	}
	checks := map[string]types.CareerRoadmapCheckin{}
	ids := map[string]bool{}
	revoked := map[string]bool{}
	loc, e := location(s.Timezone)
	if e != nil {
		return nil, e
	}
	if _, e = civil(s.OriginalWindowStart, loc); e != nil {
		return nil, e
	}
	for _, c := range s.Checkins {
		if !canonicalID(c.ID) || ids[c.ID] || !canonicalID(c.TaskID) || (c.Kind != "complete" && c.Kind != "progress") || !text(c.Note, 2000, true) || !eventTime(c.CreatedAt) {
			return nil, invalid("checkin")
		}
		if _, e = civil(c.ReportedDate, loc); e != nil || c.ReportedDate < s.OriginalWindowStart || c.ReportedDate > c.CreatedAt.In(loc).Format("2006-01-02") {
			return nil, invalid("reported_date")
		}
		checks[c.ID] = c
		ids[c.ID] = true
	}
	for _, r := range s.Revocations {
		c, ok := checks[r.CheckinID]
		if !canonicalID(r.ID) || ids[r.ID] || !ok || revoked[r.CheckinID] || !text(r.Reason, 2000, false) || !eventTime(r.CreatedAt) || r.CreatedAt.Before(c.CreatedAt) {
			return nil, invalid("revocation")
		}
		ids[r.ID] = true
		revoked[r.CheckinID] = true
	}
	done := map[string]types.CareerRoadmapCheckin{}
	tasks := taskMap(s.Tasks)
	for _, c := range s.Checkins {
		if c.Kind == "complete" && !revoked[c.ID] {
			if _, ok := done[c.TaskID]; ok {
				return nil, invalid("duplicate_completion", c.TaskID)
			}
			if _, ok := tasks[c.TaskID]; !ok {
				return nil, invalid("missing_completed_task", c.TaskID)
			}
			done[c.TaskID] = c
		}
	}
	for id := range done {
		for _, dep := range tasks[id].DependencyIDs {
			if _, ok := done[dep]; !ok {
				return nil, invalid("completion_dependency", id)
			}
		}
	}
	return done, nil
}
func progress(s *types.CareerRoadmapSnapshot, done map[string]types.CareerRoadmapCheckin) []types.CareerRoadmapTaskProgress {
	out := make([]types.CareerRoadmapTaskProgress, 0, len(s.Tasks))
	for _, task := range s.Tasks {
		p := types.CareerRoadmapTaskProgress{TaskID: task.ID, Status: "planned"}
		if c, ok := done[task.ID]; ok {
			id, at := c.ID, c.CreatedAt
			p.Status = "completed"
			p.CompletedCheckinID = &id
			p.CompletedAt = &at
		}
		out = append(out, p)
	}
	return out
}

// Progress constructs the projection after an authorized edit; it does not grant
// permission to change events, source pins or completed task content.
func Progress(s *types.CareerRoadmapSnapshot) ([]types.CareerRoadmapTaskProgress, error) {
	if s == nil {
		return nil, invalid("snapshot")
	}
	done, e := activeCompletions(s)
	if e != nil {
		return nil, e
	}
	return progress(s, done), nil
}
func snapshot(s *types.CareerRoadmapSnapshot) (map[string]types.CareerRoadmapCheckin, error) {
	if s == nil || !canonicalID(s.ID) || s.Revision < 1 || s.Revision > types.CareerRoadmapMaxRevisions || s.Origin != types.CareerRoadmapOrigin || s.WindowDays != types.CareerRoadmapWindowDays || s.ResourceVerification != "unverified" {
		return nil, invalid("snapshot")
	}
	if e := budget(s, types.CareerRoadmapMaxSnapshotBytes); e != nil {
		return nil, e
	}
	done, e := activeCompletions(s)
	if e != nil {
		return nil, e
	}
	if e = validateContent(s.CareerRoadmapPlanContent, done, true); e != nil {
		return nil, e
	}
	// Projection order follows task order; compare timestamps by instant, not zone pointer.
	expected := progress(s, done)
	if len(expected) != len(s.TaskProgress) {
		return nil, invalid("progress")
	}
	for i, p := range expected {
		q := s.TaskProgress[i]
		if p.TaskID != q.TaskID || p.Status != q.Status || !reflect.DeepEqual(p.CompletedCheckinID, q.CompletedCheckinID) {
			return nil, invalid("progress")
		}
		if (p.CompletedAt == nil) != (q.CompletedAt == nil) || (p.CompletedAt != nil && !p.CompletedAt.Equal(*q.CompletedAt)) {
			return nil, invalid("progress")
		}
	}
	return done, nil
}
func ValidateSnapshot(s *types.CareerRoadmapSnapshot) error { _, e := snapshot(s); return e }
func ApplyCheckin(current *types.CareerRoadmapSnapshot, event types.CareerRoadmapCheckin, now time.Time) (*types.CareerRoadmapSnapshot, error) {
	done, e := snapshot(current)
	if e != nil {
		return nil, e
	}
	if !eventTime(now) || !event.CreatedAt.Equal(now) || !canonicalID(event.ID) || !canonicalID(event.TaskID) || (event.Kind != "progress" && event.Kind != "complete") || !text(event.Note, 2000, true) {
		return nil, invalid("checkin")
	}
	tasks := taskMap(current.Tasks)
	task, ok := tasks[event.TaskID]
	if !ok {
		return nil, invalid("task_id")
	}
	for _, c := range current.Checkins {
		if c.ID == event.ID {
			return nil, types.ErrCareerConflict
		}
	}
	for _, r := range current.Revocations {
		if r.ID == event.ID {
			return nil, types.ErrCareerConflict
		}
	}
	if event.Kind == "complete" {
		if _, ok := done[event.TaskID]; ok {
			return nil, types.ErrCareerConflict
		}
		for _, dep := range task.DependencyIDs {
			if _, ok := done[dep]; !ok {
				return nil, types.ErrCareerConflict
			}
		}
	}
	out, e := clone(current)
	if e != nil {
		return nil, invalid("snapshot")
	}
	out.Checkins = append(out.Checkins, event)
	done, e = activeCompletions(out)
	if e != nil {
		return nil, e
	}
	out.TaskProgress = progress(out, done)
	if e = ValidateSnapshot(out); e != nil {
		return nil, e
	}
	return out, nil
}
func ApplyRevocation(current *types.CareerRoadmapSnapshot, event types.CareerRoadmapRevocation, now time.Time) (*types.CareerRoadmapSnapshot, error) {
	done, e := snapshot(current)
	if e != nil {
		return nil, e
	}
	if !eventTime(now) || !event.CreatedAt.Equal(now) || !canonicalID(event.ID) || !canonicalID(event.CheckinID) || !text(event.Reason, 2000, false) {
		return nil, invalid("revocation")
	}
	var target *types.CareerRoadmapCheckin
	for i, c := range current.Checkins {
		if c.ID == event.ID {
			return nil, types.ErrCareerConflict
		}
		if c.ID == event.CheckinID {
			target = &current.Checkins[i]
		}
	}
	if target == nil {
		return nil, invalid("checkin_id")
	}
	for _, r := range current.Revocations {
		if r.ID == event.ID || r.CheckinID == event.CheckinID {
			return nil, types.ErrCareerConflict
		}
	}
	if target.Kind == "complete" {
		children := map[string][]string{}
		for _, task := range current.Tasks {
			for _, dep := range task.DependencyIDs {
				children[dep] = append(children[dep], task.ID)
			}
		}
		visited := map[string]bool{target.TaskID: true}
		queue := []string{target.TaskID}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			for _, child := range children[id] {
				if visited[child] {
					continue
				}
				visited[child] = true
				if _, ok := done[child]; ok {
					return nil, types.ErrCareerConflict
				}
				queue = append(queue, child)
			}
		}
	}
	out, e := clone(current)
	if e != nil {
		return nil, invalid("snapshot")
	}
	out.Revocations = append(out.Revocations, event)
	done, e = activeCompletions(out)
	if e != nil {
		return nil, e
	}
	out.TaskProgress = progress(out, done)
	if e = ValidateSnapshot(out); e != nil {
		if errors.Is(e, types.ErrCareerRoadmapLimit) {
			return nil, e
		}
		return nil, types.ErrCareerConflict
	}
	return out, nil
}

// StableTaskIDs is intentionally private: all public scheduling output sorts UUIDs.
func sortedTaskIDs(tasks []types.CareerRoadmapTask) []string {
	ids := make([]string, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	sort.Strings(ids)
	return ids
}
