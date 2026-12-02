package careerrewrite

import (
	"github.com/Tencent/WeKnora/internal/types"
	"reflect"
)

func (p *Prepared) setBaseline(resume, job *types.CareerStructure, base *types.CareerApprovedPreview) error {
	p.baseline = []types.CareerApprovedTextBlock{}
	original := map[string]types.CareerApprovedTextBlock{}
	groups := map[string]int{}
	for i, group := range p.groups {
		block := types.CareerApprovedTextBlock{ID: group.ID, Members: []types.CareerApprovedTextMember{}}
		for _, member := range group.Members {
			block.Members = append(block.Members, types.CareerApprovedTextMember{ClaimID: member.ID, Text: member.Value, Origin: member.Origin})
		}
		original[group.ID] = block
		groups[group.ID] = i
		p.order = append(p.order, group.ID)
	}
	if base == nil {
		for _, id := range p.order {
			p.baseline = append(p.baseline, original[id])
		}
		return nil
	}
	basis := types.CareerMatchBasis{Resume: types.CareerMatchPin{StructureID: resume.ID, Revision: resume.Revision, Source: resume.Basis}, Job: types.CareerMatchPin{StructureID: job.ID, Revision: job.Revision, Source: job.Basis}}
	if !id(base.Version.ID) || !reflect.DeepEqual(base.Version.Basis, basis) || !reflect.DeepEqual(base.Version.BlockOrder, base.BlockOrder) || len(base.Groups) != len(p.groups) || len(base.BlockOrder) != len(p.groups) {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for i, group := range base.Groups {
		index, ok := groups[group.ID]
		if !ok || seen[group.ID] || group.ID != base.BlockOrder[i] || !reflect.DeepEqual(group.Members, p.groups[index].Members) {
			return ErrInvalid
		}
		seen[group.ID] = true
	}
	p.order = append([]string(nil), base.BlockOrder...)
	if base.Version.Operation == "" {
		if base.RewriteDocument != nil {
			return ErrInvalid
		}
		for _, id := range p.order {
			p.baseline = append(p.baseline, original[id])
		}
		return nil
	}
	if base.Version.Operation != types.CareerGenerationRewrite || base.RewriteDocument == nil || base.RewriteDocument.SchemaVersion != DocumentSchemaVersion || len(base.RewriteDocument.Blocks) != len(p.groups) {
		return ErrInvalid
	}
	for i, block := range base.RewriteDocument.Blocks {
		old, ok := original[block.ID]
		if !ok || block.ID != p.order[i] || len(block.Members) != len(old.Members) {
			return ErrInvalid
		}
		group := p.groups[groups[block.ID]]
		for j, member := range block.Members {
			source := old.Members[j]
			if member.ClaimID != source.ClaimID || !text(member.Text) {
				return ErrInvalid
			}
			switch member.Origin {
			case "source_literal", "manual":
				if member.Text != source.Text || member.Origin != source.Origin {
					return ErrInvalid
				}
			case "user_accepted_model":
				if !narrative(group.Members[j]) || group.Members[j].Status != "confirmed" {
					return ErrInvalid
				}
			default:
				return ErrInvalid
			}
		}
	}
	p.baseline = clone(base.RewriteDocument.Blocks)
	return nil
}
