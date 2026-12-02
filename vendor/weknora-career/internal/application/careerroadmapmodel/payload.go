package careerroadmapmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	domain "github.com/Tencent/WeKnora/internal/careerroadmap"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"reflect"
)

const maxInputBytes = 256 * 1024

func digest(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func key(v any) string         { raw, _ := json.Marshal(v); return string(raw) }
func payload(in types.CareerRoadmapGenerationInput) ([]byte, error) {
	if domain.ValidateSnapshot(&in.Snapshot) != nil || in.Evidence == nil || !adjustmentSelectionValid(in) {
		return nil, InvalidInput
	}
	refs := map[string]bool{}
	if seed := in.Snapshot.GenerationSeed; seed != nil {
		for _, ref := range seed.SourceRefs {
			refs[key(ref)] = true
		}
	}
	for _, t := range in.Snapshot.Tasks {
		for _, r := range t.SourceRefs {
			refs[key(r)] = true
		}
	}
	seen := map[string]bool{}
	for _, e := range in.Evidence {
		k := key(e.Ref)
		if !refs[k] || seen[k] || !types.InterviewTextValid(e.Text, 16000, false) {
			return nil, InvalidInput
		}
		seen[k] = true
	}
	if len(seen) != len(refs) {
		return nil, InvalidInput
	}
	raw, e := json.Marshal(in)
	if e != nil || len(raw) > maxInputBytes {
		return nil, InvalidInput
	}
	return raw, nil
}

func adjustmentSelectionValid(in types.CareerRoadmapGenerationInput) bool {
	if !types.CareerRoadmapAdjustmentIDsValid(in.AdjustmentTaskIDs) {
		return false
	}
	if in.AdjustmentTaskIDs == nil {
		return true
	}
	available := map[string]bool{}
	for _, task := range in.Snapshot.Tasks {
		available[task.ID] = true
	}
	// Even revoked or progress-only reports freeze their task; selecting it must
	// fail before disclosure or send, rather than waiting for model output.
	for _, event := range in.Snapshot.Checkins {
		available[event.TaskID] = false
	}
	for _, id := range in.AdjustmentTaskIDs {
		if !available[id] {
			return false
		}
	}
	return true
}

func adjustmentOutputValid(in types.CareerRoadmapGenerationInput, out types.CareerRoadmapPlanContent) bool {
	if in.AdjustmentTaskIDs == nil {
		return true
	}
	if len(out.Tasks) != len(in.Snapshot.Tasks) {
		return false
	}
	selected := map[string]bool{}
	for _, id := range in.AdjustmentTaskIDs {
		selected[id] = true
	}
	// A full proposal preserves array identity and every unselected field; a
	// model cannot disguise replacement or reordering as a local adjustment.
	for i, old := range in.Snapshot.Tasks {
		if out.Tasks[i].ID != old.ID || (!selected[old.ID] && !reflect.DeepEqual(out.Tasks[i], old)) {
			return false
		}
	}
	return true
}
func Messages(in types.CareerRoadmapGenerationInput) ([]types.CareerRoadmapGenerationMessage, error) {
	raw, e := payload(in)
	if e != nil {
		return nil, e
	}
	_, system := roadmapPrompt(in)
	out := []types.CareerRoadmapGenerationMessage{{Role: "system", Content: system}, {Role: "user", Content: userPrefix + string(raw)}}
	for _, m := range out {
		v := api.Message{Role: m.Role, Content: m.Content}
		if api.NeutralizeMessageSpecialTokens(v).Content != v.Content {
			return nil, InvalidInput
		}
	}
	return out, nil
}
func PayloadDigest(in types.CareerRoadmapGenerationInput) (string, error) {
	raw, e := payload(in)
	if e != nil {
		return "", e
	}
	return digest(raw), nil
}
func ProtocolDigest(in types.CareerRoadmapGenerationInput) (string, error) {
	m, e := Messages(in)
	if e != nil {
		return "", e
	}
	raw, e := json.Marshal(struct {
		Version  string
		Messages []types.CareerRoadmapGenerationMessage
	}{roadmapProtocol(in), m})
	if e != nil {
		return "", InvalidInput
	}
	return digest(raw), nil
}

// ValidateOutput rejects the whole response on any invalid or invented structure.
// It cannot prove prose truth or learning quality; user review remains mandatory.
func ValidateOutput(in types.CareerRoadmapGenerationInput, raw []byte) (*types.CareerRoadmapPlanContent, error) {
	if _, e := payload(in); e != nil {
		return nil, e
	}
	var out types.CareerRoadmapPlanContent
	if strictDecode(raw, types.CareerRoadmapMaxRequestBytes, &out) != nil {
		return nil, InvalidOutput
	}
	canonical, e := json.Marshal(out)
	if e != nil || !exactShape(raw, canonical) {
		return nil, InvalidOutput
	}
	old := in.Snapshot
	if len(out.Tasks) == 0 || !adjustmentOutputValid(in, out) {
		return nil, InvalidOutput
	}
	if !reflect.DeepEqual(out.ConfirmedGoal, old.ConfirmedGoal) || out.Timezone != old.Timezone || out.WindowStart != old.WindowStart || out.DailyCapacityMinutes != old.DailyCapacityMinutes || domain.ValidateEdit(&old, out) != nil {
		return nil, InvalidOutput
	}
	protected := map[string]bool{}
	for _, event := range old.Checkins {
		protected[event.TaskID] = true
	}
	next := map[string]types.CareerRoadmapTask{}
	for _, t := range out.Tasks {
		next[t.ID] = t
	}
	refs, resources := map[string]bool{}, map[string]bool{}
	if seed := old.GenerationSeed; seed != nil {
		for _, ref := range seed.SourceRefs {
			refs[key(ref)] = true
		}
		for _, r := range seed.Resources {
			resources[key(r)] = true
		}
	}
	for _, t := range old.Tasks {
		if protected[t.ID] {
			n, ok := next[t.ID]
			if !ok || !reflect.DeepEqual(n, t) {
				return nil, InvalidOutput
			}
		}
		for _, r := range t.SourceRefs {
			refs[key(r)] = true
		}
		for _, r := range t.Resources {
			resources[key(r)] = true
		}
	}
	usedRefs := map[string]bool{}
	for _, t := range out.Tasks {
		for _, r := range t.SourceRefs {
			if !refs[key(r)] {
				return nil, InvalidOutput
			}
			usedRefs[key(r)] = true
		}
		for _, r := range t.Resources {
			if !resources[key(r)] {
				return nil, InvalidOutput
			}
		}
	}
	if seed := old.GenerationSeed; seed != nil {
		for _, ref := range seed.SourceRefs {
			if !usedRefs[key(ref)] {
				return nil, InvalidOutput
			}
		}
	}
	return &out, nil
}
