package service

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

type approvedExportRepo struct {
	calls int
	read  func(int) (*types.CareerApprovedPreview, error)
}

func (r *approvedExportRepo) ApprovedPreview(_ context.Context, _ string, _ ...string) (*types.CareerApprovedPreview, error) {
	r.calls++
	return r.read(r.calls)
}
func exportPreviewFixture(ctx context.Context) *types.CareerApprovedPreview {
	scope, _ := types.CareerScopeFromContext(ctx)
	block := uuid.NewString()
	return &types.CareerApprovedPreview{
		Version:    types.CareerApprovedComposition{ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID, BlockOrder: []string{block}},
		BlockOrder: []string{block},
		Groups:     []types.CareerCompositionGroup{{ID: block, Members: []types.CareerStructureClaim{{ID: uuid.NewString(), Status: "confirmed", Value: "确认的原文", Field: "private-field-not-for-export"}}}},
	}
}
func TestCareerApprovedExportServiceProjectionAndRecheck(t *testing.T) {
	for _, format := range []string{"docx", "pdf"} {
		t.Run(format, func(t *testing.T) { exerciseApprovedExportProjection(t, format) })
	}
}
func exerciseApprovedExportProjection(t *testing.T, format string) {
	_, ctx, _ := compositionFixture()
	p := exportPreviewFixture(ctx)
	repo := &approvedExportRepo{read: func(int) (*types.CareerApprovedPreview, error) { return p, nil }}
	rendered := 0
	s := &careerApprovedExportService{repo: repo, render: func(d careerdocx.Document) ([]byte, error) {
		rendered++
		require.Empty(t, d.Mode)
		require.Equal(t, careerdocx.Document{Blocks: []careerdocx.Block{{Paragraphs: []string{"确认的原文"}}}}, d)
		return []byte("synthetic-docx"), nil
	}}
	s.renderPDF = s.render
	download := s.DOCX
	if format == "pdf" {
		download = s.PDF
	}
	data, err := download(ctx, p.Version.ID)
	require.NoError(t, err)
	require.Equal(t, []byte("synthetic-docx"), data)
	require.Equal(t, 2, repo.calls)
	require.Equal(t, 1, rendered)
	_, err = download(context.Background(), p.Version.ID)
	require.Error(t, err)
	_, err = download(ctx, "bad-id")
	require.Error(t, err)
	require.Equal(t, 2, repo.calls)
}
func TestCareerApprovedExportServiceNeverReturnsBytesAfterChange(t *testing.T) {
	for _, format := range []string{"docx", "pdf"} {
		t.Run(format, func(t *testing.T) { exerciseApprovedExportChanges(t, format) })
	}
}
func exerciseApprovedExportChanges(t *testing.T, format string) {
	for _, scenario := range []string{"revoked", "deleted", "version", "order", "claim", "scope", "line-ending", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			_, base, _ := compositionFixture()
			ctx, cancel := context.WithCancel(base)
			defer cancel()
			before := exportPreviewFixture(ctx)
			after := exportPreviewFixture(ctx)
			after.Version = before.Version
			after.BlockOrder = append([]string{}, before.BlockOrder...)
			after.Groups = append([]types.CareerCompositionGroup{}, before.Groups...)
			after.Groups[0].Members = append([]types.CareerStructureClaim{}, before.Groups[0].Members...)
			repo := &approvedExportRepo{read: func(call int) (*types.CareerApprovedPreview, error) {
				if call == 1 {
					return before, nil
				}
				switch scenario {
				case "revoked":
					return nil, types.ErrCareerForbidden
				case "deleted":
					return nil, types.ErrCareerNotFound
				case "version":
					after.Version.ReviewRevision++
				case "order":
					after.BlockOrder = []string{uuid.NewString()}
				case "claim":
					after.Groups[0].Members[0].Status = "proposed"
				case "scope":
					after.Version.SubjectID = "web_user:someone-else"
				}
				return after, nil
			}}
			s := &careerApprovedExportService{repo: repo, render: func(careerdocx.Document) ([]byte, error) {
				if scenario == "line-ending" {
					return nil, careerdocx.ErrLineEnding
				}
				if scenario == "cancelled" {
					cancel()
				}
				return []byte("MUST-NOT-LEAK"), nil
			}}
			s.renderPDF = s.render
			download := s.DOCX
			if format == "pdf" {
				download = s.PDF
			}
			data, err := download(ctx, before.Version.ID)
			require.Error(t, err)
			require.Nil(t, data)
			if scenario == "line-ending" {
				require.True(t, errors.Is(err, careerdocx.ErrLineEnding))
			}
		})
	}
}
func TestCareerApprovedExportServiceRejectsUnconfirmedBeforeRendering(t *testing.T) {
	_, ctx, _ := compositionFixture()
	p := exportPreviewFixture(ctx)
	p.Groups[0].Members[0].Status = "proposed"
	repo := &approvedExportRepo{read: func(int) (*types.CareerApprovedPreview, error) { return p, nil }}
	s := &careerApprovedExportService{repo: repo, render: func(careerdocx.Document) ([]byte, error) { t.Fatal("rendered unconfirmed content"); return nil, nil }}
	data, err := s.DOCX(ctx, p.Version.ID)
	require.Error(t, err)
	require.Nil(t, data)
	require.Equal(t, 1, repo.calls)
}

func rewriteExportFixture(t *testing.T, ctx context.Context) *types.CareerApprovedPreview {
	t.Helper()
	p := exportPreviewFixture(ctx)
	p.Groups[0].Members[0].Origin = "source_literal"
	p.Groups[0].Members = append(p.Groups[0].Members, types.CareerStructureClaim{ID: uuid.NewString(), Status: "confirmed", Origin: "manual", Value: "手工保留的原文"})
	p.Version.Operation = types.CareerGenerationRewrite
	p.RewriteDocument = &types.CareerApprovedRewriteDocument{SchemaVersion: "career-approved-rewrite-document/v1", Blocks: []types.CareerApprovedTextBlock{{ID: p.Groups[0].ID, Members: []types.CareerApprovedTextMember{{ClaimID: p.Groups[0].Members[0].ID, Text: "明确批准的新措辞 😀é", Origin: "user_accepted_model"}, {ClaimID: p.Groups[0].Members[1].ID, Text: p.Groups[0].Members[1].Value, Origin: "manual"}}}}}
	raw, e := json.Marshal(p.RewriteDocument)
	require.NoError(t, e)
	p.Version.RewriteJSON = raw
	p.Version.RewriteByteSize = int64(len(raw))
	p.Version.RewriteDigest = approvedTextHash(raw)
	return p
}
func TestCareerApprovedExportServiceRewriteTextPreviewAndTwoFormats(t *testing.T) {
	_, ctx, _ := compositionFixture()
	p := rewriteExportFixture(t, ctx)
	repo := &approvedExportRepo{read: func(int) (*types.CareerApprovedPreview, error) { return p, nil }}
	service := NewCareerApprovedExportService(repo).(*careerApprovedExportService)
	for _, format := range []string{"docx", "pdf"} {
		rendered := 0
		render := func(d careerdocx.Document) ([]byte, error) {
			rendered++
			require.Equal(t, careerdocx.ModeRewrite, d.Mode)
			require.Equal(t, []string{"明确批准的新措辞 😀é", "手工保留的原文"}, d.Blocks[0].Paragraphs)
			wire, _ := json.Marshal(d)
			require.NotContains(t, string(wire), p.Groups[0].Members[0].ID)
			require.NotContains(t, string(wire), "private-field-not-for-export")
			return []byte("BUFFERED_SYNTHETIC_" + format), nil
		}
		service.render, service.renderPDF = render, render
		var bytes []byte
		var e error
		if format == "docx" {
			bytes, e = service.DOCX(ctx, p.Version.ID)
		} else {
			bytes, e = service.PDF(ctx, p.Version.ID)
		}
		require.ErrorIs(t, e, types.ErrCareerConflict)
		require.Empty(t, bytes)
		require.Zero(t, rendered, "an old client cannot download rewritten text")
		if format == "docx" {
			bytes, e = service.DOCX(ctx, p.Version.ID, types.CareerGenerationRewrite)
		} else {
			bytes, e = service.PDF(ctx, p.Version.ID, types.CareerGenerationRewrite)
		}
		require.NoError(t, e)
		require.NotEmpty(t, bytes)
		require.Equal(t, 1, rendered)
	}
	preview, e := service.TextPreview(ctx, p.Version.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.Equal(t, p.Version, preview.Version)
	require.Equal(t, p.RewriteDocument.Blocks, preview.Blocks)
	require.Equal(t, p.Version.RewriteDigest, preview.ContentSHA256)
	raw, e := json.Marshal(preview)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "RewriteJSON")
	require.NotContains(t, string(raw), "tenant_id")
	require.Equal(t, "确认的原文", p.Groups[0].Members[0].Value, "rendering must not overwrite original claim provenance")
	_, e = service.TextPreview(ctx, p.Version.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerApprovedExportServiceRewriteRecheckAndCorruption(t *testing.T) {
	for _, change := range []string{"deleted", "changed_text", "changed_digest", "wrong_claim", "unknown_schema"} {
		t.Run(change, func(t *testing.T) {
			_, ctx, _ := compositionFixture()
			p := rewriteExportFixture(t, ctx)
			repo := &approvedExportRepo{read: func(call int) (*types.CareerApprovedPreview, error) {
				if call == 1 {
					return p, nil
				}
				if change == "deleted" {
					return nil, types.ErrCareerNotFound
				}
				raw, _ := json.Marshal(p.RewriteDocument)
				var doc types.CareerApprovedRewriteDocument
				require.NoError(t, json.Unmarshal(raw, &doc))
				copy := *p
				copy.RewriteDocument = &doc
				switch change {
				case "changed_text":
					doc.Blocks[0].Members[0].Text = "unexpected replacement"
				case "changed_digest":
					copy.Version.RewriteDigest = "wrong"
				case "wrong_claim":
					doc.Blocks[0].Members[0].ClaimID = uuid.NewString()
				case "unknown_schema":
					doc.SchemaVersion = "unrecognized/v99"
				}
				return &copy, nil
			}}
			s := NewCareerApprovedExportService(repo).(*careerApprovedExportService)
			s.render = func(careerdocx.Document) ([]byte, error) {
				return []byte("already rendered but not authorized to release"), nil
			}
			body, e := s.DOCX(ctx, p.Version.ID, types.CareerGenerationRewrite)
			require.Error(t, e)
			require.Empty(t, body)
		})
	}
}
