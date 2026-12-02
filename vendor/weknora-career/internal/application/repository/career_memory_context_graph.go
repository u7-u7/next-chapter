package repository

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type careerGraphNode struct{ Kind, ID string }
type careerGraphEdge struct {
	ChildKind, ChildID, ParentKind, ParentID string
	Published                                bool
}

func stringRevision(n int64) string     { return fmt.Sprint(n) }
func graphKey(n careerGraphNode) string { return n.Kind + ":" + n.ID }

// Read adjacent roots lazily; unrelated owner objects do not exhaust this walk.
func careerGraphWalk(tx *gorm.DB, s types.CareerScope, start []careerGraphNode, reverse, legacy bool) ([]careerGraphNode, []careerGraphEdge, error) {
	nodes := []careerGraphNode{}
	edges := []careerGraphEdge{}
	seen := map[string]int{}
	edgeSeen := map[string]bool{}
	var visit func(careerGraphNode, int, map[string]bool) error
	visit = func(n careerGraphNode, depth int, path map[string]bool) error {
		if depth > types.CareerMemoryContextMaxGraphDepth {
			return types.ErrCareerMemoryContextLimit
		}
		k := graphKey(n)
		if path[k] {
			return types.ErrCareerMemoryDependencyCycle
		}
		if previous, ok := seen[k]; ok && previous >= depth {
			return nil
		}
		if _, ok := seen[k]; !ok {
			nodes = append(nodes, n)
		}
		seen[k] = depth
		if len(nodes) > types.CareerMemoryContextMaxGraphNodes {
			return types.ErrCareerMemoryContextLimit
		}
		path[k] = true
		defer delete(path, k)
		var next []careerGraphEdge
		q := documentScope(tx, s).Table("career_memory_context_edges")
		if reverse {
			q = q.Where("parent_kind=? AND parent_id=?", n.Kind, n.ID)
		} else {
			q = q.Where("child_kind=? AND child_id=?", n.Kind, n.ID)
		}
		if legacy {
			q = q.Where("published=false")
		}
		if e := q.Order("child_kind,child_id,parent_kind,parent_id,published").Limit(types.CareerMemoryContextMaxGraphEdges + 1).Find(&next).Error; e != nil {
			return e
		}
		for _, v := range next {
			b, _ := json.Marshal(v)
			if !edgeSeen[string(b)] {
				edgeSeen[string(b)] = true
				edges = append(edges, v)
				if len(edges) > types.CareerMemoryContextMaxGraphEdges {
					return types.ErrCareerMemoryContextLimit
				}
			}
			to := careerGraphNode{v.ParentKind, v.ParentID}
			if reverse {
				to = careerGraphNode{v.ChildKind, v.ChildID}
			}
			if e := visit(to, depth+1, path); e != nil {
				return e
			}
		}
		return nil
	}
	for _, n := range start {
		if e := visit(n, 0, map[string]bool{}); e != nil {
			return nil, nil, e
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return graphKey(nodes[i]) < graphKey(nodes[j]) })
	sort.Slice(edges, func(i, j int) bool {
		a, _ := json.Marshal(edges[i])
		b, _ := json.Marshal(edges[j])
		return string(a) < string(b)
	})
	return nodes, edges, nil
}
func careerCheckPublishedMemoryCycle(tx *gorm.DB, s types.CareerScope, sessionID string, selected []types.CareerInterviewMemorySelection) error {
	starts := []careerGraphNode{}
	for _, v := range selected {
		starts = append(starts, careerGraphNode{"memory", v.MemoryID})
	}
	nodes, _, e := careerGraphWalk(tx, s, starts, false, false)
	if e != nil {
		return e
	}
	for _, n := range nodes {
		if n.Kind == "interview" && n.ID == sessionID {
			return types.ErrCareerMemoryDependencyCycle
		}
	}
	return nil
}
func careerRequireLegacyDeletionConsent(tx *gorm.DB, s types.CareerScope, target types.CareerDeletionTarget) error {
	// D2 supports legacy non-PG sources, but155 cannot be created there.
	if tx.Dialector.Name() != "postgres" {
		return nil
	}

	if _, e := careerActiveMembership(tx, s, true); e != nil {
		return e
	}
	root := []careerGraphNode{{target.Kind, target.ID}}
	old, _, e := careerGraphWalk(tx, s, root, true, true)
	if e != nil {
		return e
	}
	full, _, e := careerGraphWalk(tx, s, root, true, false)
	if e != nil {
		return e
	}
	baseline := map[string]bool{}
	for _, n := range old {
		baseline[graphKey(n)] = true
	}
	for _, n := range full {
		if n.Kind == "interview" && !baseline[graphKey(n)] {
			return types.ErrCareerCascadeConsentRequired
		}
	}
	return nil
}
func careerGraphRootItem(tx *gorm.DB, s types.CareerScope, n careerGraphNode) (types.CareerDeletionImpactItem, error) {
	item := types.CareerDeletionImpactItem{Kind: n.Kind, ID: n.ID, Action: "delete"}
	table, revision := "", "current_revision"
	switch n.Kind {
	case "resume", "job":
		table = "career_documents"
		revision = "revision"
	case "match":
		table = "career_match_reports"
	case "interview":
		table = "career_interview_sessions"
		revision = "revision"
	case "memory":
		table = "career_memories"
	case "roadmap":
		table = "career_roadmaps"
	case "composition":
		table = "career_compositions"
	case "evaluation":
		table = "career_evaluation_datasets"
	default:
		return item, types.ErrCareerConflict
	}
	var v struct {
		Revision  int64
		CreatedAt time.Time
	}
	q := documentScope(tx, s).Table(table).Select(revision+" AS revision,created_at").Where("id=?", n.ID)
	if n.Kind == "resume" || n.Kind == "job" {
		q = q.Where("kind=?", n.Kind)
	}
	if e := q.Take(&v).Error; e != nil {
		return item, structureNotFound(e)
	}
	item.Revision = v.Revision
	item.CreatedAt = v.CreatedAt
	return item, nil
}
