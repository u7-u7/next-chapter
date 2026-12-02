// Package careerroadmap validates user-confirmed plans. It performs no inference,
// model calls, resource fetching, clock reads, persistence or authorization.
package careerroadmap

import (
	"encoding/json"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func invalid(reason string, ids ...string) error {
	sort.Strings(ids)
	return &types.CareerRoadmapValidationError{Reason: reason, TaskIDs: ids}
}
func canonicalID(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u != uuid.Nil && u.String() == s
}
func text(s string, n int, empty bool) bool { return types.InterviewTextValid(s, n, empty) }
func location(zone string) (*time.Location, error) {
	if len(zone) > 100 || (zone != "UTC" && !strings.Contains(zone, "/")) || strings.Contains(zone, "..") {
		return nil, invalid("timezone")
	}
	loc, e := time.LoadLocation(zone)
	if e != nil {
		return nil, invalid("timezone")
	}
	return loc, nil
}

// Parse civil labels in UTC for calendar arithmetic, not elapsed-time arithmetic.
// Noon is used only to reject dates entirely absent in a location (e.g. Apia 2011).
func civil(s string, loc *time.Location) (time.Time, error) {
	if len(s) != 10 {
		return time.Time{}, invalid("date")
	}
	d, e := time.Parse("2006-01-02", s)
	if e != nil || d.Year() < 1 || d.Year() > 9999 || d.Format("2006-01-02") != s {
		return time.Time{}, invalid("date")
	}
	noon := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, loc)
	if noon.Format("2006-01-02") != s {
		return time.Time{}, invalid("date")
	}
	return d, nil
}
func window(start, zone string) ([]string, *time.Location, error) {
	loc, e := location(zone)
	if e != nil {
		return nil, nil, e
	}
	d, e := civil(start, loc)
	if e != nil {
		return nil, nil, e
	}
	days := make([]string, types.CareerRoadmapWindowDays)
	for i := range days {
		v := d.AddDate(0, 0, i)
		if v.Year() > 9999 {
			return nil, nil, invalid("date")
		}
		days[i] = v.Format("2006-01-02")
		if _, e = civil(days[i], loc); e != nil {
			return nil, nil, e
		}
	}
	return days, loc, nil
}
func budget(v interface{}, max int) error {
	b, e := json.Marshal(v)
	if e != nil {
		return invalid("json")
	}
	if len(b) > max {
		return types.ErrCareerRoadmapLimit
	}
	return nil
}
func uniqueText(values []string, max int) (map[string]bool, error) {
	if len(values) > max {
		return nil, types.ErrCareerRoadmapLimit
	}
	seen := map[string]bool{}
	for _, s := range values {
		if !text(s, 200, false) || seen[s] {
			return nil, invalid("skills")
		}
		seen[s] = true
	}
	return seen, nil
}
func resource(r types.CareerRoadmapResource) bool {
	return text(r.Title, 200, false) && ResourceURLValid(r.URL)
}

// ResourceURLValid preserves the existing storage syntax rules. It performs no
// DNS, reachability or network admission; transport must separately pin public IPs.
func ResourceURLValid(raw string) bool {
	if len(raw) > types.CareerRoadmapMaxURLBytes || !text(raw, types.CareerRoadmapMaxURLBytes, false) {
		return false
	}
	for _, c := range raw {
		if unicode.IsSpace(c) || unicode.IsControl(c) {
			return false
		}
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return false
	}
	// Never fetch. Also refuse obvious credential-bearing links rather than storing secrets.
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return false
	}
	for key := range q {
		switch strings.ToLower(key) {
		case "token", "access_token", "api_key", "apikey", "password", "secret", "authorization", "x-amz-signature", "x-amz-credential":
			return false
		}
	}
	return true
}
func sourceRef(r types.CareerRoadmapSourceRef) bool {
	switch r.Kind {
	case "match_requirement":
		return canonicalID(r.ReportID) && r.Revision >= 1 && r.Revision <= types.CareerMatchMaxRevisions && canonicalID(r.RequirementID) && r.RunID == "" && r.DimensionID == ""
	case "interview_review_dimension":
		return canonicalID(r.RunID) && r.ReportID == "" && r.Revision == 0 && r.RequirementID == "" && (r.DimensionID == "relevance" || r.DimensionID == "reasoning" || r.DimensionID == "evidence_specificity" || r.DimensionID == "communication")
	}
	return false
}
func generationSeed(seed *types.CareerRoadmapGenerationSeed) error {
	if seed == nil {
		return nil
	}
	if seed.SourceRefs == nil || seed.Resources == nil || len(seed.SourceRefs) < 1 || len(seed.SourceRefs) > types.CareerRoadmapMaxSourceRefs || len(seed.Resources) > types.CareerRoadmapMaxResources {
		return invalid("generation_seed")
	}
	refs := map[types.CareerRoadmapSourceRef]bool{}
	for _, ref := range seed.SourceRefs {
		if !sourceRef(ref) || refs[ref] {
			return invalid("generation_seed_source")
		}
		refs[ref] = true
	}
	resources := map[types.CareerRoadmapResource]bool{}
	for _, r := range seed.Resources {
		if !resource(r) || resources[r] {
			return invalid("generation_seed_resource")
		}
		resources[r] = true
	}
	return nil
}

func taskMap(tasks []types.CareerRoadmapTask) map[string]types.CareerRoadmapTask {
	m := map[string]types.CareerRoadmapTask{}
	for _, t := range tasks {
		m[t.ID] = t
	}
	return m
}

// topological is stable Kahn order; UUID ordering breaks every ready-set tie.
func topological(tasks []types.CareerRoadmapTask) ([]string, error) {
	indegree := map[string]int{}
	children := map[string][]string{}
	for _, t := range tasks {
		indegree[t.ID] = len(t.DependencyIDs)
		for _, d := range t.DependencyIDs {
			children[d] = append(children[d], t.ID)
		}
	}
	ready := []string{}
	for id, n := range indegree {
		if n == 0 {
			ready = append(ready, id)
		}
	}
	out := []string{}
	for len(ready) > 0 {
		sort.Strings(ready)
		id := ready[0]
		ready = ready[1:]
		out = append(out, id)
		for _, c := range children[id] {
			indegree[c]--
			if indegree[c] == 0 {
				ready = append(ready, c)
			}
		}
	}
	if len(out) != len(tasks) {
		ids := []string{}
		for id, n := range indegree {
			if n > 0 {
				ids = append(ids, id)
			}
		}
		return nil, invalid("dependency_cycle", ids...)
	}
	return out, nil
}
func validateContent(c types.CareerRoadmapPlanContent, done map[string]types.CareerRoadmapCheckin, checkSchedule bool) error {
	if e := budget(c, types.CareerRoadmapMaxRequestBytes); e != nil {
		return e
	}
	if !c.ConfirmedGoal.UserConfirmed || !text(c.ConfirmedGoal.Title, 200, false) || !text(c.ConfirmedGoal.TargetRole, 200, true) {
		return invalid("goal")
	}
	skills, e := uniqueText(c.ConfirmedGoal.Skills, types.CareerRoadmapMaxSkills)
	if e != nil {
		return e
	}
	days, loc, e := window(c.WindowStart, c.Timezone)
	if e != nil {
		return e
	}
	if c.DailyCapacityMinutes < 1 || c.DailyCapacityMinutes > types.CareerRoadmapMaxMinutes {
		return invalid("capacity")
	}
	if e = generationSeed(c.GenerationSeed); e != nil {
		return e
	}
	if len(c.Tasks) > types.CareerRoadmapMaxTasks || (len(c.Tasks) == 0 && c.GenerationSeed == nil) {
		return types.ErrCareerRoadmapLimit
	}
	if c.GenerationSeed != nil && c.Tasks == nil {
		return invalid("tasks")
	}

	tasks := map[string]types.CareerRoadmapTask{}
	edges := 0
	used := map[string]int{}
	for _, t := range c.Tasks {
		if !canonicalID(t.ID) {
			return invalid("task_id")
		}
		if _, ok := tasks[t.ID]; ok {
			return invalid("duplicate_task", t.ID)
		}
		tasks[t.ID] = t
		if !text(t.Title, 200, false) || !text(t.Description, 2000, true) {
			return invalid("task_text", t.ID)
		}
		keys, e := uniqueText(t.SkillKeys, types.CareerRoadmapMaxTaskSkills)
		if e != nil {
			return e
		}
		for key := range keys {
			if !skills[key] {
				return invalid("unknown_skill", t.ID)
			}
		}
		if t.EstimateMinutes < 1 || t.EstimateMinutes > types.CareerRoadmapMaxMinutes {
			return invalid("estimate", t.ID)
		}
		if _, e = civil(t.ScheduledDate, loc); e != nil {
			return invalid("task_date", t.ID)
		}
		_, completed := done[t.ID]
		inside := t.ScheduledDate >= days[0] && t.ScheduledDate <= days[len(days)-1]
		if checkSchedule && !completed && !inside {
			return invalid("outside_window", t.ID)
		}
		if checkSchedule && inside {
			used[t.ScheduledDate] += t.EstimateMinutes
		}
		if len(t.DependencyIDs) > types.CareerRoadmapMaxDependencies || len(t.Resources) > types.CareerRoadmapMaxResources || len(t.SourceRefs) > types.CareerRoadmapMaxSourceRefs {
			return types.ErrCareerRoadmapLimit
		}
		edges += len(t.DependencyIDs)
		seen := map[string]bool{}
		for _, d := range t.DependencyIDs {
			if !canonicalID(d) || d == t.ID || seen[d] {
				return invalid("dependency", t.ID)
			}
			seen[d] = true
		}
		for _, r := range t.Resources {
			if !resource(r) {
				return invalid("resource", t.ID)
			}
		}
		refs := map[types.CareerRoadmapSourceRef]bool{}
		for _, r := range t.SourceRefs {
			if !sourceRef(r) || refs[r] {
				return invalid("source_ref", t.ID)
			}
			refs[r] = true
		}
	}
	if edges > types.CareerRoadmapMaxEdges {
		return types.ErrCareerRoadmapLimit
	}
	for _, t := range c.Tasks {
		for _, id := range t.DependencyIDs {
			d, ok := tasks[id]
			if !ok {
				return invalid("missing_dependency", t.ID)
			}
			if checkSchedule && d.ScheduledDate > t.ScheduledDate {
				return invalid("dependency_date", t.ID)
			}
		}
	}
	if _, e = topological(c.Tasks); e != nil {
		return e
	}
	if checkSchedule {
		for _, n := range used {
			if n > c.DailyCapacityMinutes {
				return invalid("daily_capacity")
			}
		}
	}
	return nil
}
func ValidateContent(c types.CareerRoadmapPlanContent) error { return validateContent(c, nil, true) }
func ValidateEdit(previous *types.CareerRoadmapSnapshot, next types.CareerRoadmapPlanContent) error {
	done, e := snapshot(previous)
	if e != nil {
		return e
	}
	if next.Timezone != previous.Timezone {
		return invalid("timezone_immutable")
	}
	if !reflect.DeepEqual(next.GenerationSeed, previous.GenerationSeed) {
		return invalid("generation_seed_immutable")
	}
	if len(previous.Tasks) > 0 && len(next.Tasks) == 0 {
		return invalid("initial_draft_restore")
	}

	tasks := taskMap(next.Tasks)
	for _, old := range previous.Tasks {
		if _, ok := done[old.ID]; ok {
			v, present := tasks[old.ID]
			if !present || !reflect.DeepEqual(old, v) {
				return types.ErrCareerConflict
			}
		}
	}
	return validateContent(next, done, true)
}
