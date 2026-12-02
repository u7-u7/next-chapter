package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerSourceTextRepository struct{ db *gorm.DB }

func NewCareerSourceTextRepository(db *gorm.DB) interfaces.CareerSourceTextRepository {
	return &careerSourceTextRepository{db: db}
}

// Snapshot is a pure private source read. In particular it does not call the
// extraction Get/List methods, which may expire queued/running tasks. No original
// binary, parser, model, queue, ordinary KB or external service is accessed.
func (r *careerSourceTextRepository) Snapshot(ctx context.Context, runID string) (out *types.CareerSourceTextSnapshot, err error) {
	if !structureID(runID) {
		return nil, types.ErrCareerNotFound
	}
	err = (&careerMatchRepository{db: r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		var run types.CareerExtractionRun
		if e = documentScope(tx, s).Clauses(clause.Locking{Strength: "SHARE"}).Where("id=?", runID).Take(&run).Error; e != nil {
			return structureNotFound(e)
		}
		if run.DocumentKind != types.CareerResume && run.DocumentKind != types.CareerJob {
			return types.ErrCareerConflict
		}
		var root types.CareerDocument
		if e = documentScope(tx, s).Clauses(clause.Locking{Strength: "SHARE"}).Where("id=?", run.DocumentID).Take(&root).Error; e != nil {
			return structureNotFound(e)
		}
		if root.Kind != run.DocumentKind {
			return types.ErrCareerConflict
		}
		var version types.CareerDocumentVersion
		if e = documentScope(tx, s).Clauses(clause.Locking{Strength: "SHARE"}).Where("id=?", run.VersionID).Take(&version).Error; e != nil {
			return structureNotFound(e)
		}
		if version.DocumentID != root.ID || version.SourceKind != "file" || version.ExtractionStatus != "not_started" || version.ExtractedText != nil || version.SHA256 != run.SourceSHA256 || !validExtractionDigest(run.SourceSHA256) || run.ParserVersion == "" || (version.MediaType != "application/pdf" && version.MediaType != "application/vnd.openxmlformats-officedocument.wordprocessingml.document") {
			return types.ErrCareerConflict
		}
		if run.Status != types.CareerExtractionSucceeded || !run.HasOutput {
			return types.ErrCareerConflict
		}
		var output types.CareerExtractionOutput
		if e = documentScope(tx, s).Clauses(clause.Locking{Strength: "SHARE"}).Where("run_id=?", run.ID).Take(&output).Error; e != nil {
			return structureNotFound(e)
		}
		out = &types.CareerSourceTextSnapshot{TenantID: s.TenantID, SubjectID: s.SubjectID, DocumentKind: run.DocumentKind, DocumentID: root.ID, VersionID: version.ID, RunID: run.ID, SourceSHA256: run.SourceSHA256, ParserVersion: run.ParserVersion, Text: output.Markdown, TextSHA256: structureDigest(output.Markdown), MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt.UTC(), UserUpdatedAt: member.UserUpdatedAt.UTC()}
		return nil
	})
	return
}
