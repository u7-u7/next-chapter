package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type careerStructureRepository struct{ db *gorm.DB }

func NewCareerStructureRepository(db *gorm.DB) interfaces.CareerStructureRepository {
	return &careerStructureRepository{db: db}
}
func (r *careerStructureRepository) owned(ctx context.Context) (*gorm.DB, types.CareerScope, error) {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return nil, scope, err
	}
	if r.db == nil {
		return nil, scope, errors.New("private structured review storage unavailable")
	}
	db := r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
	if _, err = careerActiveMembership(db, scope, false); err != nil {
		return nil, scope, err
	}
	return db, scope, nil
}
func structureLock(tx *gorm.DB, scope types.CareerScope) error {
	if err := lockCareerSourceOwner(tx, scope); err != nil {
		return err
	}
	_, err := careerActiveMembership(tx, scope, true)
	return err
}
func structureID(id string) bool {
	v, err := uuid.Parse(id)
	return err == nil && v != uuid.Nil && v.String() == id
}
func structureDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
func structureNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return types.ErrCareerNotFound
	}
	return err
}
func structureSource(tx *gorm.DB, scope types.CareerScope, kind, docID, versionID string, runID *string) (*types.CareerStructureSource, error) {
	if (kind != types.CareerResume && kind != types.CareerJob) || !structureID(docID) || !structureID(versionID) {
		return nil, types.ErrCareerNotFound
	}
	if _, err := documentFind(tx, scope, kind, docID, false); err != nil {
		return nil, err
	}
	var version types.CareerDocumentVersion
	if err := documentScope(tx, scope).Clauses(clause.Locking{Strength: "SHARE"}).Where("id=? AND document_id=?", versionID, docID).Take(&version).Error; err != nil {
		return nil, structureNotFound(err)
	}
	if err := access.RequireCareerSourceOwner(tx.Statement.Context, version.TenantID, version.SubjectID); err != nil {
		return nil, err
	}
	result := &types.CareerStructureSource{Basis: types.CareerStructureBasis{DocumentID: docID, VersionID: versionID, DocumentKind: kind, SourceSHA256: version.SHA256, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Blocks: []types.SourceBlock{}}
	if kind == types.CareerJob && version.SourceKind == "manual" {
		if runID != nil {
			return nil, types.ErrCareerStructureInvalid
		}
		if version.SourceKind != "manual" || version.ExtractionStatus != "provided" || version.ExtractedText == nil {
			return nil, types.ErrCareerConflict
		}
		result.Text = *version.ExtractedText
		result.Basis.SourceProvenance = "provided_job_text"
		if structureDigest(result.Text) != version.SHA256 {
			return nil, types.ErrCareerConflict
		}
	} else {
		if runID == nil || !structureID(*runID) {
			return nil, types.ErrCareerNotFound
		}
		var run types.CareerExtractionRun
		if err := documentScope(tx, scope).Clauses(clause.Locking{Strength: "SHARE"}).Where("id=? AND document_id=? AND version_id=?", *runID, docID, versionID).Take(&run).Error; err != nil {
			return nil, structureNotFound(err)
		}
		if run.DocumentKind != kind || version.SourceKind != "file" || run.SourceSHA256 != version.SHA256 || run.Status != types.CareerExtractionSucceeded || !run.HasOutput {
			return nil, types.ErrCareerConflict
		}
		var output types.CareerExtractionOutput
		if err := documentScope(tx, scope).Clauses(clause.Locking{Strength: "SHARE"}).Where("run_id=?", run.ID).Take(&output).Error; err != nil {
			return nil, structureNotFound(err)
		}
		result.Text = output.Markdown
		result.Basis.SourceProvenance = "extracted_resume"
		if kind == types.CareerJob {
			result.Basis.SourceProvenance = "extracted_job"
		}
		result.Basis.ExtractionRunID = &run.ID
		result.Basis.ParserVersion = &run.ParserVersion
		for _, block := range output.SourceBlocks {
			result.Blocks = append(result.Blocks, types.SourceBlock{Start: block.Start, End: block.End, Locator: block.Locator})
		}
	}
	if !utf8.ValidString(result.Text) || len(result.Text) == 0 || len(result.Text) > 1024*1024 {
		return nil, types.ErrCareerConflict
	}
	result.Basis.TextSHA256 = structureDigest(result.Text)
	return result, nil
}
func (r *careerStructureRepository) Basis(ctx context.Context, kind, docID, versionID string, runID *string) (*types.CareerStructureSource, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	var result *types.CareerStructureSource
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		var err error
		result, err = structureSource(tx, scope, kind, docID, versionID, runID)
		return err
	})
	return result, err
}
func structureSetBasis(set *types.CareerStructureSet) types.CareerStructureBasis {
	return types.CareerStructureBasis{DocumentID: set.DocumentID, VersionID: set.VersionID, DocumentKind: set.DocumentKind, SourceSHA256: set.SourceSHA256, TextSHA256: set.TextSHA256, SourceProvenance: set.SourceProvenance, ExtractionRunID: set.ExtractionRunID, ParserVersion: set.ParserVersion, SchemaVersion: set.SchemaVersion, RulesetVersion: set.RulesetVersion}
}
func structureFind(tx *gorm.DB, scope types.CareerScope, id string) (*types.CareerStructureSet, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var set types.CareerStructureSet
	if err := documentScope(tx, scope).Where("id=?", id).Take(&set).Error; err != nil {
		return nil, structureNotFound(err)
	}
	if err := access.RequireCareerSourceOwner(tx.Statement.Context, set.TenantID, set.SubjectID); err != nil {
		return nil, err
	}
	return &set, nil
}
func structureLive(tx *gorm.DB, scope types.CareerScope, set *types.CareerStructureSet) (*types.CareerStructureSource, error) {
	source, err := structureSource(tx, scope, set.DocumentKind, set.DocumentID, set.VersionID, set.ExtractionRunID)
	if err != nil {
		return nil, err
	}
	// Historical rule/schema versions identify the saved interpretation, not the
	// live source. Future generator upgrades must not make history unreadable.
	source.Basis.SchemaVersion = set.SchemaVersion
	source.Basis.RulesetVersion = set.RulesetVersion
	if !reflect.DeepEqual(source.Basis, structureSetBasis(set)) {
		return nil, types.ErrCareerConflict
	}
	return source, nil
}
func structureRead(tx *gorm.DB, scope types.CareerScope, set *types.CareerStructureSet, revision int) (*types.CareerStructure, error) {
	if revision == 0 {
		revision = set.CurrentRevision
	}
	if revision < 1 {
		return nil, types.ErrCareerNotFound
	}
	var snapshot types.CareerStructureSnapshot
	if err := documentScope(tx, scope).Where("set_id=? AND revision=?", set.ID, revision).Take(&snapshot).Error; err != nil {
		return nil, structureNotFound(err)
	}
	if snapshot.Claims == nil {
		snapshot.Claims = []types.CareerStructureClaim{}
	}
	if snapshot.Diagnostics == nil {
		snapshot.Diagnostics = []types.CareerStructureDiagnostic{}
	}
	return &types.CareerStructure{ID: set.ID, Basis: structureSetBasis(set), Revision: revision, CreatedAt: set.CreatedAt.UTC(), UpdatedAt: snapshot.CreatedAt.UTC(), Claims: snapshot.Claims, Diagnostics: snapshot.Diagnostics}, nil
}
func structureSnapshot(set *types.CareerStructureSet, claims []types.CareerStructureClaim, diagnostics []types.CareerStructureDiagnostic, source *types.CareerStructureSource, revision int, now time.Time) (*types.CareerStructureSnapshot, error) {
	if len(claims) > types.CareerStructureMaxClaims {
		return nil, types.ErrCareerStructureLimit
	}
	// This is defense in depth: the pure engine remains the authoritative source
	// for grouping/provenance/coverage. Persist no unbounded or forged quote data.
	// Do not mutate caller-owned slices; concurrent CAS attempts may share them.
	claims = append([]types.CareerStructureClaim(nil), claims...)
	for i := range claims {
		claims[i].Evidence = append([]types.CareerStructureEvidence(nil), claims[i].Evidence...)
	}
	text := []rune(source.Text)
	ids := map[string]bool{}
	groups := map[string]string{}
	confirmed := 0
	for i := range claims {
		claim := &claims[i]
		if claim.Evidence == nil {
			claim.Evidence = []types.CareerStructureEvidence{}
		}
		if !structureID(claim.ID) || !structureID(claim.GroupID) || ids[claim.ID] || !utf8.ValidString(claim.Value) || strings.ContainsRune(claim.Value, 0) {
			return nil, types.ErrCareerStructureInvalid
		}
		ids[claim.ID] = true
		if kind, ok := groups[claim.GroupID]; ok && kind != claim.Kind {
			return nil, types.ErrCareerStructureInvalid
		}
		groups[claim.GroupID] = claim.Kind
		if utf8.RuneCountInString(claim.Value) > types.CareerStructureMaxValueRunes || len(claim.Evidence) > types.CareerStructureMaxEvidence {
			return nil, types.ErrCareerStructureLimit
		}
		if claim.Status != "proposed" && claim.Status != "confirmed" && claim.Status != "rejected" {
			return nil, types.ErrCareerStructureInvalid
		}
		if claim.Status == "confirmed" {
			confirmed++
		}
		if claim.Origin != "source_literal" && claim.Origin != "manual" {
			return nil, types.ErrCareerStructureInvalid
		}
		if claim.EvidenceUse != "support" && claim.EvidenceUse != "context" && claim.EvidenceUse != "none" {
			return nil, types.ErrCareerStructureInvalid
		}
		if (source.Basis.DocumentKind == types.CareerResume && claim.Kind == "jd_requirement") || (source.Basis.DocumentKind == types.CareerJob && claim.Kind != "jd_requirement" && claim.Kind != "unclassified") {
			return nil, types.ErrCareerStructureInvalid
		}
		if !structureKindField(claim.Kind, claim.Field) {
			return nil, types.ErrCareerStructureInvalid
		}
		for j := range claim.Evidence {
			ev := &claim.Evidence[j]
			if ev.Locators == nil {
				ev.Locators = []types.SourceLocator{}
			}
			if ev.Start < 0 || ev.End <= ev.Start || ev.End > len(text) {
				return nil, types.ErrCareerStructureInvalid
			}
			if ev.End-ev.Start > types.CareerStructureMaxValueRunes || utf8.RuneCountInString(ev.Quote) > types.CareerStructureMaxValueRunes {
				return nil, types.ErrCareerStructureLimit
			}
			if ev.Quote != string(text[ev.Start:ev.End]) || ev.QuoteSHA256 != structureDigest(ev.Quote) {
				return nil, types.ErrCareerStructureInvalid
			}
			if ev.Coverage != "full" && ev.Coverage != "partial" && ev.Coverage != "unknown" {
				return nil, types.ErrCareerStructureInvalid
			}
		}
		if claim.Origin == "source_literal" && (len(claim.Evidence) != 1 || claim.Value != claim.Evidence[0].Quote || claim.EvidenceUse != "support") {
			return nil, types.ErrCareerStructureInvalid
		}
		if claim.Origin == "manual" && ((len(claim.Evidence) == 0 && claim.EvidenceUse != "none") || (len(claim.Evidence) > 0 && claim.EvidenceUse != "context") || claim.RuleID != nil) {
			return nil, types.ErrCareerStructureInvalid
		}
	}
	if claims == nil {
		claims = []types.CareerStructureClaim{}
	}
	if diagnostics == nil {
		diagnostics = []types.CareerStructureDiagnostic{}
	}
	snapshot := &types.CareerStructureSnapshot{SetID: set.ID, Revision: revision, TenantID: set.TenantID, SubjectID: set.SubjectID, Claims: claims, Diagnostics: diagnostics, ClaimCount: len(claims), ConfirmedCount: confirmed, CreatedAt: now}
	// Measure the complete public snapshot, including immutable basis and timestamps.
	encoded, err := json.Marshal(&types.CareerStructure{ID: set.ID, Basis: structureSetBasis(set), Revision: revision, CreatedAt: set.CreatedAt, UpdatedAt: now, Claims: claims, Diagnostics: diagnostics})
	if err != nil {
		return nil, types.ErrCareerStructureInvalid
	}
	if len(encoded) > types.CareerStructureMaxSnapshotBytes {
		return nil, types.ErrCareerStructureLimit
	}
	snapshot.ByteSize = int64(len(encoded))
	return snapshot, nil
}
func structureKindField(kind, field string) bool {
	fields := map[string][]string{
		"education":      {"statement", "institution", "degree", "major", "description"},
		"experience":     {"statement", "organization", "role", "description"},
		"project":        {"statement", "name", "organization", "role", "description"},
		"skill":          {"statement", "skill_name", "description"},
		"jd_requirement": {"statement", "requirement", "description"},
		"unclassified":   {"statement", "description"},
	}
	for _, allowed := range fields[kind] {
		if field == allowed {
			return true
		}
	}
	return false
}
func structureCapacity(tx *gorm.DB, scope types.CareerScope, bytes int64) error {
	var used int64
	if err := documentScope(tx, scope).Model(&types.CareerStructureSnapshot{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; err != nil {
		return err
	}
	if used+bytes > types.CareerStructureMaxOwnerBytes {
		return types.ErrCareerStructureLimit
	}
	return nil
}
func (r *careerStructureRepository) Create(ctx context.Context, input types.CareerStructureCreate) (*types.CareerStructure, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	if !validExtractionDigest(input.IdempotencyKey) {
		return nil, types.ErrCareerStructureInvalid
	}
	basisBytes, err := json.Marshal(input.Basis)
	if err != nil {
		return nil, types.ErrCareerStructureInvalid
	}
	key := input.IdempotencyKey
	fingerprint := structureDigest(string(basisBytes))
	var result *types.CareerStructure
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		var receipt types.CareerStructureReceipt
		err := documentScope(tx, scope).Where("request_key=?", key).Take(&receipt).Error
		if err == nil {
			if receipt.SetID == nil {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			set, err := structureFind(tx, scope, *receipt.SetID)
			if err != nil {
				return err
			}
			if _, err = structureLive(tx, scope, set); err != nil {
				return err
			}
			result, err = structureRead(tx, scope, set, 0)
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		source, err := structureSource(tx, scope, input.Basis.DocumentKind, input.Basis.DocumentID, input.Basis.VersionID, input.Basis.ExtractionRunID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(source.Basis, input.Basis) {
			return types.ErrCareerConflict
		}
		var count int64
		if err := documentScope(tx, scope).Model(&types.CareerStructureSet{}).Where("version_id=?", source.Basis.VersionID).Count(&count).Error; err != nil {
			return err
		}
		if count >= types.CareerStructureMaxSetsPerVersion {
			return types.ErrCareerStructureLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		b := source.Basis
		set := &types.CareerStructureSet{ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID, DocumentID: b.DocumentID, VersionID: b.VersionID, DocumentKind: b.DocumentKind, SourceSHA256: b.SourceSHA256, TextSHA256: b.TextSHA256, SourceProvenance: b.SourceProvenance, ExtractionRunID: b.ExtractionRunID, ParserVersion: b.ParserVersion, SchemaVersion: b.SchemaVersion, RulesetVersion: b.RulesetVersion, CurrentRevision: 1, CreatedAt: now, UpdatedAt: now}
		snapshot, err := structureSnapshot(set, input.Claims, input.Diagnostics, source, 1, now)
		if err != nil {
			return err
		}
		if err = structureCapacity(tx, scope, snapshot.ByteSize); err != nil {
			return err
		}
		if err = tx.Create(set).Error; err != nil {
			return err
		}
		if err = tx.Create(snapshot).Error; err != nil {
			return err
		}
		receipt = types.CareerStructureReceipt{TenantID: scope.TenantID, SubjectID: scope.SubjectID, RequestKey: key, Fingerprint: fingerprint, SetID: &set.ID}
		if err = tx.Create(&receipt).Error; err != nil {
			return err
		}
		result, err = structureRead(tx, scope, set, 1)
		return err
	})
	return result, err
}
func (r *careerStructureRepository) Get(ctx context.Context, id string, revision int) (*types.CareerStructure, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	var result *types.CareerStructure
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		set, err := structureFind(tx, scope, id)
		if err != nil {
			return err
		}
		if err = access.RequireCareerSourceOwner(ctx, set.TenantID, set.SubjectID); err != nil {
			return err
		}
		if _, err = structureLive(tx, scope, set); err != nil {
			return err
		}
		result, err = structureRead(tx, scope, set, revision)
		return err
	})
	return result, err
}
func (r *careerStructureRepository) Review(ctx context.Context, id string, expected int, claims []types.CareerStructureClaim, diagnostics []types.CareerStructureDiagnostic) (*types.CareerStructure, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, err
	}
	var result *types.CareerStructure
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		set, err := structureFind(tx, scope, id)
		if err != nil {
			return err
		}
		source, err := structureLive(tx, scope, set)
		if err != nil {
			return err
		}
		if expected != set.CurrentRevision {
			return types.ErrCareerConflict
		}
		if expected >= types.CareerStructureMaxRevisions {
			return types.ErrCareerStructureLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		snapshot, err := structureSnapshot(set, claims, diagnostics, source, expected+1, now)
		if err != nil {
			return err
		}
		if err = structureCapacity(tx, scope, snapshot.ByteSize); err != nil {
			return err
		}
		resultUpdate := documentScope(tx, scope).Model(&types.CareerStructureSet{}).Where("id=? AND current_revision=?", id, expected).Updates(map[string]any{"current_revision": expected + 1, "updated_at": now})
		if resultUpdate.Error != nil {
			return resultUpdate.Error
		}
		if resultUpdate.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		if err = tx.Create(snapshot).Error; err != nil {
			return err
		}
		set.CurrentRevision = expected + 1
		set.UpdatedAt = now
		result, err = structureRead(tx, scope, set, 0)
		return err
	})
	return result, err
}
func structurePage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerStructureInvalid
	}
	return nil
}
func (r *careerStructureRepository) List(ctx context.Context, kind, docID, versionID string, limit, offset int) ([]*types.CareerStructureSummary, int64, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err = structurePage(limit, offset); err != nil {
		return nil, 0, err
	}
	rows := []*types.CareerStructureSummary{}
	var total int64
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		if !structureID(docID) || !structureID(versionID) {
			return types.ErrCareerNotFound
		}
		if _, err := documentFind(tx, scope, kind, docID, false); err != nil {
			return err
		}
		var version types.CareerDocumentVersion
		if err := documentScope(tx, scope).Where("id=? AND document_id=?", versionID, docID).Take(&version).Error; err != nil {
			return structureNotFound(err)
		}
		query := func() *gorm.DB {
			return documentScope(tx, scope).Model(&types.CareerStructureSet{}).Where("document_id=? AND version_id=? AND document_kind=?", docID, versionID, kind)
		}
		if err := query().Count(&total).Error; err != nil {
			return err
		}
		var sets []types.CareerStructureSet
		if err := query().Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&sets).Error; err != nil {
			return err
		}
		for i := range sets {
			set := &sets[i]
			if _, err := structureLive(tx, scope, set); err != nil {
				return err
			}
			var snapshot types.CareerStructureSnapshot
			if err := documentScope(tx, scope).Select("claim_count,confirmed_count").Where("set_id=? AND revision=?", set.ID, set.CurrentRevision).Take(&snapshot).Error; err != nil {
				return structureNotFound(err)
			}
			rows = append(rows, &types.CareerStructureSummary{ID: set.ID, Basis: structureSetBasis(set), Revision: set.CurrentRevision, CreatedAt: set.CreatedAt.UTC(), UpdatedAt: set.UpdatedAt.UTC(), ClaimCount: snapshot.ClaimCount, ConfirmedCount: snapshot.ConfirmedCount})
		}
		return nil
	})
	return rows, total, err
}
func (r *careerStructureRepository) Revisions(ctx context.Context, id string, limit, offset int) ([]*types.CareerStructureRevisionSummary, int64, error) {
	db, scope, err := r.owned(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err = structurePage(limit, offset); err != nil {
		return nil, 0, err
	}
	rows := []*types.CareerStructureRevisionSummary{}
	var total int64
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		set, err := structureFind(tx, scope, id)
		if err != nil {
			return err
		}
		if _, err = structureLive(tx, scope, set); err != nil {
			return err
		}
		query := func() *gorm.DB {
			return documentScope(tx, scope).Model(&types.CareerStructureSnapshot{}).Where("set_id=?", id)
		}
		if err = query().Count(&total).Error; err != nil {
			return err
		}
		if err = query().Select("revision,created_at,claim_count,confirmed_count").Order("revision DESC").Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			row.CreatedAt = row.CreatedAt.UTC()
		}
		return nil
	})
	return rows, total, err
}
