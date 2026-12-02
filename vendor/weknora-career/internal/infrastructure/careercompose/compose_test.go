package careercompose

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func fixture() (*types.CareerStructure, *types.CareerStructure) {
	makeS := func(kind string) *types.CareerStructure {
		return &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: types.CareerStructureBasis{DocumentKind: kind, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}}
	}
	r, j := makeS(types.CareerResume), makeS(types.CareerJob)
	for _, value := range []string{"甲公司，实习生，2023—2024，未独立带队", "乙项目，仅协助，并非负责人", "Go：基础了解，不熟练"} {
		r.Claims = append(r.Claims, types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "statement", Value: value, Status: "confirmed", Origin: "source_literal", EvidenceUse: "support"})
	}
	j.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "jd_requirement", Field: "requirement", Value: "需要项目经验", Status: "confirmed", Origin: "manual", EvidenceUse: "none"}}
	return r, j
}
func output(order []string) []byte {
	b, _ := json.Marshal(modelOutput{GroupOrder: order, RequirementLinks: []Link{}})
	return b
}
func perms(a []string) [][]string {
	if len(a) == 0 {
		return [][]string{{}}
	}
	out := [][]string{}
	for i, v := range a {
		rest := append([]string{}, a[:i]...)
		rest = append(rest, a[i+1:]...)
		for _, p := range perms(rest) {
			out = append(out, append([]string{v}, p...))
		}
	}
	return out
}
func TestPermutationsAndAllDecisionsPreserveWholeFacts(t *testing.T) {
	r, j := fixture()
	p, e := prepareFixture(r, j)
	require.NoError(t, e)
	original := p.Groups()
	ids := []string{}
	for _, g := range original {
		ids = append(ids, g.ID)
	}
	for _, order := range perms(ids) {
		proposal, e := p.Parse(output(order))
		require.NoError(t, e)
		for _, s := range proposal.Suggestions {
			require.Equal(t, "pending", s.Status)
		}
		for mask := 0; mask < 27; mask++ {
			n := mask
			decisions := []Decision{}
			states := map[string]string{}
			accepted := []string{}
			for _, id := range ids {
				state := []string{"pending", "rejected", "accepted"}[n%3]
				n /= 3
				decisions = append(decisions, Decision{id, state})
				states[id] = state
			}
			for _, id := range order {
				if states[id] == "accepted" {
					accepted = append(accepted, id)
				}
			}
			preview, e := proposal.Preview(decisions)
			require.NoError(t, e)
			seen := map[string]bool{}
			k := 0
			for i, g := range preview.Groups {
				require.False(t, seen[g.ID])
				seen[g.ID] = true
				wantID := ids[i]
				if states[ids[i]] == "accepted" {
					wantID = accepted[k]
					k++
				}
				require.Equal(t, wantID, g.ID)
				for _, original := range original {
					if original.ID == g.ID {
						require.Equal(t, original, g)
					}
				}
			}
			require.Len(t, seen, len(ids))
		}
	}
}
func TestLockedGroupsAndManualProvenanceStayLiteral(t *testing.T) {
	r, j := fixture()
	r.Claims[1].Status = "proposed"
	r.Claims[2].Origin = "manual"
	p, e := prepareFixture(r, j)
	require.NoError(t, e)
	require.Len(t, p.ModelInput().Groups, 2)
	order := []string{r.Claims[2].GroupID, r.Claims[0].GroupID}
	proposal, e := p.Parse(output(order))
	require.NoError(t, e)
	preview, e := proposal.Preview([]Decision{{order[0], "accepted"}, {order[1], "pending"}})
	require.NoError(t, e)
	require.Equal(t, p.Groups(), preview.Groups)
	require.False(t, preview.CanConfirm)
	require.Equal(t, "accepted_no_visible_move", preview.Diff[2].Reason)
	preview, e = proposal.Preview([]Decision{{order[0], "accepted"}, {order[1], "accepted"}})
	require.NoError(t, e)
	require.Equal(t, r.Claims[1], preview.Groups[1].Members[0])
	require.Equal(t, "manual", preview.Groups[0].Members[0].Origin)
	require.Equal(t, r.Claims[2].Value, preview.Groups[0].Members[0].Value)
	require.False(t, preview.CanConfirm)
}
func TestStrictOutputRejectsRepairAndInventedData(t *testing.T) {
	r, j := fixture()
	p, e := prepareFixture(r, j)
	require.NoError(t, e)
	ids := []string{}
	for _, g := range p.Groups() {
		ids = append(ids, g.ID)
	}
	good := string(output(ids))
	for _, raw := range []string{good + "{}", strings.Replace(good, "group_order", "GROUP_ORDER", 1), `{"group_order":[],"group_order":[]}`, strings.Replace(good, `"requirement_links":[]`, `"requirement_links":[],"new_value":"CEO"`, 1), `{"group_order":["\ud800"]}`, `{"group_order":["\udc00"]}`, string(output([]string{ids[0], ids[0], ids[2]})), string(output([]string{ids[0], ids[1], uuid.NewString()})), string(output(ids[:2])), `null`, strings.Repeat(" ", MaxOutputBytes+1), string([]byte{0xff})} {
		_, e = p.Parse([]byte(raw))
		require.Error(t, e, raw)
	}
	links := modelOutput{GroupOrder: ids, RequirementLinks: []Link{{GroupID: ids[0], RequirementIDs: []string{j.Claims[0].ID}}}}
	b, _ := json.Marshal(links)
	_, e = p.Parse(b)
	require.NoError(t, e)
	links.RequirementLinks[0].RequirementIDs = []string{uuid.NewString()}
	b, _ = json.Marshal(links)
	_, e = p.Parse(b)
	require.Error(t, e)
}
func TestSourceImmutabilityAndRejectedLayouts(t *testing.T) {
	r, j := fixture()
	p, e := prepareFixture(r, j)
	require.NoError(t, e)
	original := p.Groups()
	r.Claims[0].Value = "mutated"
	groups := p.Groups()
	groups[0].Members[0].Value = "mutated again"
	require.Equal(t, original, p.Groups())
	require.False(t, p.SameSource(r, j))
	r, j = fixture()
	r.Claims = append(r.Claims, r.Claims[0])
	r.Claims[3].ID = uuid.NewString()
	_, e = prepareFixture(r, j)
	require.ErrorIs(t, e, ErrLayout)
	r, j = fixture()
	r.Claims[0].Value = string([]byte{0xff})
	_, e = prepareFixture(r, j)
	require.ErrorIs(t, e, ErrInvalid)
}

func TestWholeGroupMembersAndExcludedContactStayUntouched(t *testing.T) {
	r, j := fixture()
	a := r.Claims[0]
	a.ID = uuid.NewString()
	a.Field = "role"
	a.Value = "并非正式负责人"
	a.Origin = "manual"
	r.Claims = append(r.Claims[:1], append([]types.CareerStructureClaim{a}, r.Claims[1:]...)...)
	contact := types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "unclassified", Field: "description", Value: "私人联系方式（合成）", Status: "confirmed", Origin: "manual"}
	r.Claims = append(r.Claims, contact)
	p, e := prepareFixture(r, j)
	require.NoError(t, e)
	require.Len(t, p.ModelInput().Groups, 3)
	raw, _ := json.Marshal(p.ModelInput())
	require.NotContains(t, string(raw), contact.Value)
	order := []string{r.Claims[3].GroupID, r.Claims[2].GroupID, r.Claims[0].GroupID}
	proposal, e := p.Parse(output(order))
	require.NoError(t, e)
	decisions := []Decision{}
	for _, id := range order {
		decisions = append(decisions, Decision{id, "accepted"})
	}
	preview, e := proposal.Preview(decisions)
	require.NoError(t, e)
	require.Equal(t, []types.CareerStructureClaim{r.Claims[0], r.Claims[1]}, preview.Groups[2].Members)
	require.Equal(t, contact, preview.Groups[3].Members[0])
	_, e = proposal.Preview(decisions[:1])
	require.Error(t, e)
	_, e = proposal.Preview([]Decision{decisions[0], decisions[0], decisions[2]})
	require.Error(t, e)
}
func TestUnicodeEscapesAndNestedKeys(t *testing.T) {
	require.False(t, validUnicodeEscapes([]byte(`"\ud800"`)))
	require.False(t, validUnicodeEscapes([]byte(`"\udc00"`)))
	require.True(t, validUnicodeEscapes([]byte(`"\ud83d\ude00"`)))
	require.True(t, validUnicodeEscapes([]byte(`"\\ud800"`)))
	require.Error(t, uniqueJSON([]byte(`{"group_order":[],"requirement_links":[{"group_id":"a","group_id":"b","requirement_ids":[]}]}`)))
	require.Error(t, uniqueJSON([]byte(`{"group_order":[],"requirement_links":[{"GROUP_ID":"a","requirement_ids":[]}]}`)))
}

func TestPersistValidatedIDsAndIgnoreMutableDisplay(t *testing.T) {
	r, j := fixture()
	p, e := prepareFixture(r, j)
	require.NoError(t, e)
	require.True(t, p.SameSource(r, j))
	ids := []string{}
	for _, g := range p.Groups() {
		ids = append(ids, g.ID)
	}
	proposal, e := p.Parse(output(ids))
	require.NoError(t, e)
	saved := proposal.ValidatedJSON()
	proposal.Suggestions[0].GroupID = uuid.NewString()
	proposal.Suggestions[0].Status = "accepted"
	proposal.ResumeID = uuid.NewString()
	require.Equal(t, saved, proposal.ValidatedJSON())
	restored, e := p.Parse(saved)
	require.NoError(t, e)
	require.Equal(t, r.ID, restored.ResumeID)
	for _, s := range restored.Suggestions {
		require.Equal(t, "pending", s.Status)
	}
	decisions := []Decision{}
	for _, id := range ids {
		decisions = append(decisions, Decision{id, "rejected"})
	}
	preview, e := proposal.Preview(decisions)
	require.NoError(t, e)
	require.Equal(t, p.Groups(), preview.Groups)
}

// Synthetic explicit reviews for legacy algorithm tests only. Production must
// never infer this review from confirmed claims.
func fixtureReview(r, j *types.CareerStructure) BoundaryReview {
	b := BoundaryReview{ResumeID: r.ID, ResumeRevision: r.Revision, ResumeBasis: r.Basis, JobID: j.ID, JobRevision: j.Revision, JobBasis: j.Basis}
	for _, c := range r.Claims {
		if len(b.Blocks) == 0 || b.Blocks[len(b.Blocks)-1].ID != c.GroupID {
			b.Blocks = append(b.Blocks, ConfirmedBlock{ID: c.GroupID, GroupIDs: []string{c.GroupID}, Confirmed: true, Movable: c.Status == "confirmed" && c.Kind != "unclassified"})
		} else if c.Status != "confirmed" {
			b.Blocks[len(b.Blocks)-1].Movable = false
		}
	}
	return b
}
func prepareFixture(r, j *types.CareerStructure) (*Prepared, error) {
	return PrepareWithBlocks(r, j, fixtureReview(r, j))
}
