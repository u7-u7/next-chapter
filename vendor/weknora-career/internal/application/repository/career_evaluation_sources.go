package repository

import (
	"encoding/json"
	domain "github.com/Tencent/WeKnora/internal/careerevaluation"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"reflect"
)

// A resolver is created only inside one already-owned transaction operation.
// No caller can submit this cache, and it must never be retained on a repository.
// Bound retained raw text/runes to eight source versions (each <=1MiB UTF8).
type evaluationSourceKey struct{ Kind, Document, Version, Run string }
type evaluationResolvedSource struct {
	source  *types.CareerStructureSource
	runes   []rune
	changed bool
}
type evaluationSourceMemo map[evaluationSourceKey]*evaluationResolvedSource

func evaluationResolve(tx *gorm.DB, s types.CareerScope, memo evaluationSourceMemo, in types.CareerEvaluationEvidenceInput, pin *types.CareerStructureBasis, memoryPin ...*types.CareerEvaluationMemoryBasis) (*types.CareerEvaluationEvidence, bool, error) {
	if in.SourceKind == "memory" {
		var bound *types.CareerEvaluationMemoryBasis
		if len(memoryPin) == 1 {
			bound = memoryPin[0]
		}
		return evaluationResolveMemory(tx, s, in, bound)
	}
	key := evaluationSourceKey{Kind: in.DocumentKind, Document: in.DocumentID, Version: in.VersionID}
	if in.ExtractionRunID != nil {
		key.Run = *in.ExtractionRunID
	}
	cached := memo[key]
	if cached == nil {
		source, e := structureSource(tx, s, in.DocumentKind, in.DocumentID, in.VersionID, in.ExtractionRunID)
		if e != nil {
			return nil, false, e
		}
		doc, e := documentFind(tx, s, in.DocumentKind, in.DocumentID, false)
		if e != nil {
			return nil, false, e
		}
		cached = &evaluationResolvedSource{source: source, runes: []rune(source.Text), changed: doc.CurrentVersionID != in.VersionID}
		if len(memo) >= 8 {
			for oldKey := range memo {
				delete(memo, oldKey)
				break
			}
		}
		memo[key] = cached
	}
	// Copy the basis: one historical item's schema pin must not mutate the cache
	// and influence validation of a different item using the same source.
	basis := cached.source.Basis
	if pin != nil {
		basis.SchemaVersion = pin.SchemaVersion
		basis.RulesetVersion = pin.RulesetVersion
		if !reflect.DeepEqual(basis, *pin) {
			return nil, false, types.ErrCareerConflict
		}
	}
	text := cached.runes
	if in.Start < 0 || in.End <= in.Start || in.End > len(text) || in.End-in.Start > types.CareerEvaluationMaxSpanRunes {
		return nil, false, types.ErrCareerEvaluationInvalid
	}
	quote := string(text[in.Start:in.End])
	out := &types.CareerEvaluationEvidence{CareerEvaluationEvidenceInput: in, Basis: basis, Quote: quote, QuoteSHA256: structureDigest(quote), Locators: []types.SourceLocator{}}
	// Exact source block metadata only: no semantic coverage or entailment inference.
	for _, block := range cached.source.Blocks {
		if block.End <= in.Start || block.Start >= in.End {
			continue
		}
		seen := false
		for _, loc := range out.Locators {
			if reflect.DeepEqual(loc, block.Locator) {
				seen = true
				break
			}
		}
		if !seen {
			out.Locators = append(out.Locators, block.Locator)
		}
	}
	return out, cached.changed, nil
}
func evaluationSources(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRecord) (types.CareerEvaluationSourceState, map[string]types.CareerEvaluationEvidence, error) {
	state := types.CareerEvaluationSourceState{}
	resolved := map[string]types.CareerEvaluationEvidence{}
	var all []types.CareerEvaluationEvidenceRecord
	if e := documentScope(tx, s).Where("dataset_id=?", row.ID).Order("document_id,version_id,extraction_run_id,evidence_id").Find(&all).Error; e != nil {
		return state, nil, e
	}
	if row.Linked != (len(all) > 0) {
		return state, nil, types.ErrCareerConflict
	}
	memo := evaluationSourceMemo{}
	for _, stored := range all {
		if !evaluationStoredSource(stored) {
			return state, nil, types.ErrCareerConflict
		}
		v, changed, e := evaluationResolve(tx, s, memo, stored.Input, &stored.Basis, stored.MemoryBasis)
		if e != nil {
			return state, nil, e
		}
		resolved[stored.EvidenceID] = *v
		state.Changed = state.Changed || changed
	}
	return state, resolved, nil
}
func evaluationBuild(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRecord, content types.CareerEvaluationDatasetContent, old *types.CareerEvaluationDatasetSnapshot) ([]types.CareerEvaluationEvidence, []types.CareerEvaluationEvidenceRecord, int64, error) {
	if e := domain.ValidateContent(content); e != nil {
		return nil, nil, 0, e
	}
	if !row.Linked && len(content.Evidence) > 0 {
		return nil, nil, 0, types.ErrCareerConflict
	}
	current := map[string]bool{}
	if old != nil {
		for _, v := range old.Evidence {
			current[v.ID] = true
		}
	}
	var existing []types.CareerEvaluationEvidenceRecord
	if e := documentScope(tx, s).Where("dataset_id=?", row.ID).Find(&existing).Error; e != nil {
		return nil, nil, 0, e
	}
	history := map[string]types.CareerEvaluationEvidenceRecord{}
	for _, v := range existing {
		history[v.EvidenceID] = v
	}
	out := []types.CareerEvaluationEvidence{}
	added := []types.CareerEvaluationEvidenceRecord{}
	keys := map[string]bool{}
	var size int64
	memo := evaluationSourceMemo{}
	for _, in := range content.Evidence {
		var pin *types.CareerStructureBasis
		var memoryPin *types.CareerEvaluationMemoryBasis
		if previous, ok := history[in.ID]; ok {
			if !current[in.ID] || !reflect.DeepEqual(previous.Input, in) {
				return nil, nil, 0, types.ErrCareerConflict
			}
			pin = &previous.Basis
			memoryPin = previous.MemoryBasis
		}
		v, _, e := evaluationResolve(tx, s, memo, in, pin, memoryPin)
		if e != nil {
			return nil, nil, 0, e
		}
		key, e := domain.EvidenceUnitKey(*v)
		if e != nil {
			return nil, nil, 0, e
		}
		if keys[key] {
			return nil, nil, 0, types.ErrCareerEvaluationInvalid
		}
		keys[key] = true
		out = append(out, *v)
		if _, ok := history[in.ID]; !ok {
			raw, e := json.Marshal(struct {
				Input       types.CareerEvaluationEvidenceInput
				Basis       types.CareerStructureBasis
				MemoryBasis *types.CareerEvaluationMemoryBasis `json:",omitempty"`
			}{in, v.Basis, v.MemoryBasis})
			if e != nil {
				return nil, nil, 0, types.ErrCareerEvaluationInvalid
			}
			record := types.CareerEvaluationEvidenceRecord{DatasetID: row.ID, EvidenceID: in.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, Input: in, Basis: v.Basis, ExtractionRunID: in.ExtractionRunID, ParserVersion: v.Basis.ParserVersion, MemoryBasis: v.MemoryBasis, ByteSize: int64(len(raw))}
			if in.SourceKind == "memory" {
				record.MemoryID, record.MemoryRevision = &in.MemoryRef.MemoryID, &in.MemoryRef.Revision
			} else {
				record.DocumentID, record.VersionID = &in.DocumentID, &in.VersionID
			}
			added = append(added, record)
			size += record.ByteSize
		}
	}
	return out, added, size, nil
}

// Catalog evidence is private annotation storage, not personalization or send
// authority. Historic confirmed bytes stay readable even after usage TTL ends.
func evaluationResolveMemory(tx *gorm.DB, s types.CareerScope, in types.CareerEvaluationEvidenceInput, pin *types.CareerEvaluationMemoryBasis) (*types.CareerEvaluationEvidence, bool, error) {
	if in.MemoryRef == nil {
		return nil, false, types.ErrCareerEvaluationInvalid
	}
	row, e := memoryFind(tx, s, in.MemoryRef.MemoryID)
	if e != nil {
		return nil, false, e
	}
	v, e := memoryRead(tx, s, row, in.MemoryRef.Revision)
	if e != nil {
		return nil, false, e
	}
	if v.Status != types.CareerMemoryConfirmed || v.ConfirmedRevision == nil || *v.ConfirmedRevision != v.Revision {
		return nil, false, types.ErrCareerConflict
	}
	changed := row.CurrentRevision != v.Revision || v.SourceState.Changed
	basis := &types.CareerEvaluationMemoryBasis{MemoryID: v.ID, Revision: v.Revision, ContentSHA256: structureDigest(v.Content)}
	if pin == nil && changed || pin != nil && !reflect.DeepEqual(pin, basis) {
		return nil, false, types.ErrCareerConflict
	}
	return &types.CareerEvaluationEvidence{CareerEvaluationEvidenceInput: in, MemoryBasis: basis, Quote: v.Content, QuoteSHA256: basis.ContentSHA256, Locators: []types.SourceLocator{}}, changed, nil
}

func evaluationStoredSource(v types.CareerEvaluationEvidenceRecord) bool {
	if v.EvidenceID != v.Input.ID {
		return false
	}
	if v.Input.SourceKind == "memory" {
		return v.Input.MemoryRef != nil && v.MemoryID != nil && *v.MemoryID == v.Input.MemoryRef.MemoryID && v.MemoryRevision != nil && *v.MemoryRevision == v.Input.MemoryRef.Revision && v.MemoryBasis != nil && v.MemoryBasis.MemoryID == *v.MemoryID && v.MemoryBasis.Revision == *v.MemoryRevision && v.DocumentID == nil && v.VersionID == nil && v.ExtractionRunID == nil && v.ParserVersion == nil && v.Basis == (types.CareerStructureBasis{})
	}
	return v.MemoryID == nil && v.MemoryRevision == nil && v.MemoryBasis == nil && v.DocumentID != nil && *v.DocumentID == v.Input.DocumentID && v.VersionID != nil && *v.VersionID == v.Input.VersionID && reflect.DeepEqual(v.ExtractionRunID, v.Input.ExtractionRunID) && reflect.DeepEqual(v.ParserVersion, v.Basis.ParserVersion)
}
