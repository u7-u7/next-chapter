package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerpdf"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type careerApprovedExportService struct {
	repo      interfaces.CareerApprovedPreviewRepository
	render    func(careerdocx.Document) ([]byte, error)
	renderPDF func(careerdocx.Document) ([]byte, error)
}

func NewCareerApprovedExportService(repo interfaces.CareerApprovedPreviewRepository) interfaces.CareerApprovedExportService {
	return &careerApprovedExportService{repo: repo, render: careerdocx.Render, renderPDF: careerpdf.Render}
}

func approvedExportDocument(ctx context.Context, id string, p *types.CareerApprovedPreview) (careerdocx.Document, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return careerdocx.Document{}, err
	}
	if p == nil || p.Version.ID != id || p.Version.TenantID != scope.TenantID || p.Version.SubjectID != scope.SubjectID {
		return careerdocx.Document{}, types.ErrCareerNotFound
	}
	if len(p.Groups) == 0 || len(p.Groups) != len(p.BlockOrder) || !reflect.DeepEqual(p.Version.BlockOrder, p.BlockOrder) {
		return careerdocx.Document{}, types.ErrCareerConflict
	}
	if p.Version.Operation == types.CareerGenerationRewrite {
		doc := p.RewriteDocument
		if doc == nil || doc.SchemaVersion != careerrewrite.DocumentSchemaVersion || len(doc.Blocks) != len(p.Groups) || !reflect.DeepEqual(doc.BaseApprovedID, p.Version.BaseApprovedID) {
			return careerdocx.Document{}, types.ErrCareerConflict
		}
		raw, e := json.Marshal(doc)
		if e != nil || !bytes.Equal(raw, p.Version.RewriteJSON) || int64(len(raw)) != p.Version.RewriteByteSize || approvedTextHash(raw) != p.Version.RewriteDigest {
			return careerdocx.Document{}, types.ErrCareerConflict
		}
		for i, b := range doc.Blocks {
			g := p.Groups[i]
			if b.ID != g.ID || len(b.Members) != len(g.Members) {
				return careerdocx.Document{}, types.ErrCareerConflict
			}
			for j, m := range b.Members {
				if m.ClaimID != g.Members[j].ID || !types.InterviewTextValid(m.Text, types.CareerStructureMaxValueRunes, false) || (m.Origin != "source_literal" && m.Origin != "manual" && m.Origin != "user_accepted_model") {
					return careerdocx.Document{}, types.ErrCareerConflict
				}
			}
		}
	} else if p.Version.Operation != "" || p.RewriteDocument != nil || len(p.Version.RewriteJSON) != 0 || p.Version.RewriteDigest != "" || p.Version.RewriteByteSize != 0 {
		return careerdocx.Document{}, types.ErrCareerConflict
	}
	d := careerdocx.Document{Blocks: make([]careerdocx.Block, 0, len(p.Groups))}
	if p.Version.Operation == types.CareerGenerationRewrite {
		d.Mode = careerdocx.ModeRewrite
	}
	seen := map[string]bool{}
	for i, g := range p.Groups {
		if g.ID == "" || seen[g.ID] || g.ID != p.BlockOrder[i] || len(g.Members) == 0 {
			return careerdocx.Document{}, types.ErrCareerConflict
		}
		seen[g.ID] = true
		b := careerdocx.Block{Paragraphs: make([]string, 0, len(g.Members))}
		for j, claim := range g.Members {
			if claim.Status != "confirmed" {
				return careerdocx.Document{}, types.ErrCareerConflict
			}
			// Deliberately project only the original claim value: not IDs, evidence,
			// locators, model rationale, requirement links, or any JD material.
			text := claim.Value
			if p.RewriteDocument != nil {
				text = p.RewriteDocument.Blocks[i].Members[j].Text
			}
			b.Paragraphs = append(b.Paragraphs, text)
		}
		d.Blocks = append(d.Blocks, b)
	}
	return d, nil
}

func (s *careerApprovedExportService) DOCX(ctx context.Context, id string, expected ...string) ([]byte, error) {
	return s.export(ctx, id, s.render, expected...)
}

func (s *careerApprovedExportService) PDF(ctx context.Context, id string, expected ...string) ([]byte, error) {
	return s.export(ctx, id, s.renderPDF, expected...)
}

func (s *careerApprovedExportService) export(ctx context.Context, id string, render func(careerdocx.Document) ([]byte, error), expected ...string) ([]byte, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	op, err := proposalExpectedOperation(expected, false)
	if err != nil {
		return nil, err
	}
	before, err := s.repo.ApprovedPreview(ctx, id, expected...)
	if err != nil {
		return nil, err
	}
	if before == nil || before.Version.Operation != op {
		return nil, types.ErrCareerConflict
	}
	doc, err := approvedExportDocument(ctx, id, before)
	if err != nil {
		return nil, err
	}
	// Repository transactions have ended before CPU rendering or HTTP writing.
	payload, err := render(doc)
	if err != nil {
		return nil, err
	}
	if len(payload) == 0 || len(payload) > careerdocx.MaxOutputBytes {
		return nil, careerdocx.ErrLimit
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	after, err := s.repo.ApprovedPreview(ctx, id, expected...)
	if err != nil {
		return nil, err
	}
	if after == nil || after.Version.Operation != op {
		return nil, types.ErrCareerConflict
	}
	checked, err := approvedExportDocument(ctx, id, after)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(before.Version, after.Version) || !reflect.DeepEqual(doc, checked) || !reflect.DeepEqual(before.Groups, after.Groups) {
		return nil, types.ErrCareerConflict
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return payload, nil
}

func approvedTextHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (s *careerApprovedExportService) TextPreview(ctx context.Context, id string, expected ...string) (*types.CareerApprovedTextView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	op, e := proposalExpectedOperation(expected, false)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	before, e := s.repo.ApprovedPreview(ctx, id, expected...)
	if e != nil {
		return nil, e
	}
	if before == nil || before.Version.Operation != op {
		return nil, types.ErrCareerConflict
	}
	document, e := approvedExportDocument(ctx, id, before)
	if e != nil {
		return nil, e
	}
	blocks := make([]types.CareerApprovedTextBlock, 0, len(before.Groups))
	for i, g := range before.Groups {
		block := types.CareerApprovedTextBlock{ID: g.ID, Members: []types.CareerApprovedTextMember{}}
		for j, m := range g.Members {
			origin := m.Origin
			if before.RewriteDocument != nil {
				origin = before.RewriteDocument.Blocks[i].Members[j].Origin
			}
			block.Members = append(block.Members, types.CareerApprovedTextMember{ClaimID: m.ID, Text: document.Blocks[i].Paragraphs[j], Origin: origin})
		}
		blocks = append(blocks, block)
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	after, e := s.repo.ApprovedPreview(ctx, id, expected...)
	if e != nil {
		return nil, e
	}
	checked, e := approvedExportDocument(ctx, id, after)
	if e != nil {
		return nil, e
	}
	if after == nil || after.Version.Operation != op || !reflect.DeepEqual(before.Version, after.Version) || !reflect.DeepEqual(before.Groups, after.Groups) || !reflect.DeepEqual(document, checked) {
		return nil, types.ErrCareerConflict
	}
	digest := before.Version.RewriteDigest
	if op == "" {
		raw, _ := json.Marshal(blocks)
		digest = approvedTextHash(raw)
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return &types.CareerApprovedTextView{Version: before.Version, Blocks: blocks, ContentSHA256: digest}, nil
}
