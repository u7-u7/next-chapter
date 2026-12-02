package careerroadmap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/types"
)

// Preview makes a deterministic proposal, not a mutation, consent or AI advice.
// Greedy earliest-fit is intentionally versioned; it is not an optimal bin-packer.
func Preview(current *types.CareerRoadmapSnapshot, in types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview, error) {
	done, e := snapshot(current)
	if e != nil {
		return nil, e
	}
	if in.ExpectedRevision != current.Revision {
		return nil, types.ErrCareerConflict
	}
	if len(current.Tasks) == 0 {
		return nil, invalid("initial_draft_reschedule")
	}

	days, _, e := window(in.WindowStart, current.Timezone)
	if e != nil {
		return nil, e
	}
	if in.DailyCapacityMinutes < 1 || in.DailyCapacityMinutes > types.CareerRoadmapMaxMinutes {
		return nil, invalid("capacity")
	}
	tasks := taskMap(current.Tasks)
	used := map[string]int{}
	dates := map[string]string{}
	for id := range done {
		t := tasks[id]
		dates[id] = t.ScheduledDate
		if t.ScheduledDate >= days[0] && t.ScheduledDate <= days[len(days)-1] {
			used[t.ScheduledDate] += t.EstimateMinutes
		}
	}
	for _, n := range used {
		if n > in.DailyCapacityMinutes {
			return nil, invalid("completed_daily_capacity")
		}
	}
	order, e := topological(current.Tasks)
	if e != nil {
		return nil, e
	}
	failed := map[string]bool{}
	for _, id := range order {
		if _, ok := done[id]; ok {
			continue
		}
		t := tasks[id]
		earliest := days[0]
		blocked := false
		for _, dep := range t.DependencyIDs {
			if failed[dep] {
				blocked = true
			}
			if dates[dep] > earliest {
				earliest = dates[dep]
			}
		}
		if !blocked {
			for _, day := range days {
				if day >= earliest && used[day]+t.EstimateMinutes <= in.DailyCapacityMinutes {
					dates[id] = day
					used[day] += t.EstimateMinutes
					break
				}
			}
		}
		if dates[id] == "" {
			failed[id] = true
		}
	}
	if len(failed) > 0 {
		ids := make([]string, 0, len(failed))
		for id := range failed {
			ids = append(ids, id)
		}
		return nil, invalid("unscheduled_tasks", ids...)
	}
	out := &types.CareerRoadmapPreview{AlgorithmVersion: types.CareerRoadmapScheduleAlgorithm, BaseRevision: current.Revision, WindowStart: in.WindowStart, DailyCapacityMinutes: in.DailyCapacityMinutes, Assignments: []types.CareerRoadmapAssignment{}}
	for _, id := range sortedTaskIDs(current.Tasks) {
		if _, ok := done[id]; !ok {
			out.Assignments = append(out.Assignments, types.CareerRoadmapAssignment{TaskID: id, ScheduledDate: dates[id]})
		}
	}
	// A persisted snapshot can roundtrip through PostgreSQL with a different time
	// zone representation. Canonicalize instants, never user civil labels/text.
	canonical, e := clone(current)
	if e != nil {
		return nil, invalid("snapshot")
	}
	canonical.CreatedAt = canonical.CreatedAt.UTC()
	canonical.UpdatedAt = canonical.UpdatedAt.UTC()
	for i := range canonical.Checkins {
		canonical.Checkins[i].CreatedAt = canonical.Checkins[i].CreatedAt.UTC()
	}
	for i := range canonical.Revocations {
		canonical.Revocations[i].CreatedAt = canonical.Revocations[i].CreatedAt.UTC()
	}
	for i := range canonical.TaskProgress {
		if p := canonical.TaskProgress[i].CompletedAt; p != nil {
			v := p.UTC()
			canonical.TaskProgress[i].CompletedAt = &v
		}
	}
	payload := struct {
		Algorithm   string
		Snapshot    *types.CareerRoadmapSnapshot
		Input       types.CareerRoadmapPreviewWrite
		Assignments []types.CareerRoadmapAssignment
	}{out.AlgorithmVersion, canonical, in, out.Assignments}
	raw, e := json.Marshal(payload)
	if e != nil {
		return nil, invalid("snapshot")
	}
	sum := sha256.Sum256(raw)
	out.Digest = hex.EncodeToString(sum[:])
	return out, nil
}

// ApplyPreview only applies an already recomputed proposal to an owned copy.
// Repository must compare the caller's complete preview under its owner/CAS lock
// and authorize every retained source before using this helper.
func ApplyPreview(current *types.CareerRoadmapSnapshot, p *types.CareerRoadmapPreview) (*types.CareerRoadmapSnapshot, error) {
	if p == nil {
		return nil, invalid("preview")
	}
	fresh, e := Preview(current, types.CareerRoadmapPreviewWrite{ExpectedRevision: p.BaseRevision, WindowStart: p.WindowStart, DailyCapacityMinutes: p.DailyCapacityMinutes})
	if e != nil {
		return nil, e
	}
	a, _ := json.Marshal(fresh)
	b, _ := json.Marshal(p)
	if string(a) != string(b) {
		return nil, types.ErrCareerConflict
	}
	out, e := clone(current)
	if e != nil {
		return nil, invalid("snapshot")
	}
	dates := map[string]string{}
	for _, a := range p.Assignments {
		dates[a.TaskID] = a.ScheduledDate
	}
	out.WindowStart = p.WindowStart
	out.DailyCapacityMinutes = p.DailyCapacityMinutes
	for i := range out.Tasks {
		if d, ok := dates[out.Tasks[i].ID]; ok {
			out.Tasks[i].ScheduledDate = d
		}
	}
	if e = ValidateEdit(current, out.CareerRoadmapPlanContent); e != nil {
		return nil, e
	}
	return out, nil
}
