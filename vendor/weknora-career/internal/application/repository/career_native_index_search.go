package repository

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *careerNativeIndexRepository) Search(ctx context.Context, in types.CareerNativeIndexSearch) ([]types.CareerNativeIndexHit, error) {
	if len(in.Selections) == 0 || len(in.Selections) > types.CareerNativePrivateMaxSelection || strings.TrimSpace(in.Query) == "" || len(in.Query) > 4096 || !utf8.ValidString(in.Query) || strings.ContainsRune(in.Query, 0) || in.TopK < 1 || in.TopK > 20 {
		return nil, types.ErrCareerNativeInvalid
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	var hits []types.CareerNativeIndexHit
	e = (&careerNativePrivateRepository{db: r.db}).WithAuthorizedSources(ctx, in.Selections, func(tx *gorm.DB, views []types.CareerNativeAuthorizedSource) error {
		if e := tx.Exec("SET LOCAL statement_timeout='4s'; SET LOCAL lock_timeout='1s'").Error; e != nil {
			return e
		}
		c, e := nativeIndexSearchCorpus(tx, scope, views)
		if e != nil {
			return e
		}
		matches, e := postgres.SearchCareerOwnerKeywords(tx, scope, views, c.ID, in.Query, in.TopK)
		if e != nil {
			return e
		}
		hits, e = nativeIndexCitations(views, matches)
		return e
	})
	if e != nil {
		return nil, nativeIndexSafeError(ctx, e)
	}
	return hits, nil
}

func nativeIndexSearchCorpus(tx *gorm.DB, s types.CareerScope, views []types.CareerNativeAuthorizedSource) (*nativeIndexCorpus, error) {
	var c nativeIndexCorpus
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&c).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if e := nativeIndexCheckCatalog(tx, c); e != nil {
		return nil, e
	}
	if e := nativeIndexHeapReady(tx, c); e != nil {
		return nil, e
	}
	// Deleted documents must not influence ranking through stale native corpus
	// statistics. Keep retrieval unavailable until a separate committed cleanup
	// transaction has actually rebuilt/verified this corpus, never acknowledge here.
	var pending bool
	if e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_native_purge_intents d
 JOIN career_native_index_publications p ON p.policy_id=d.policy_id
 WHERE p.corpus_id=? AND d.state='pending')`, c.ID).Scan(&pending).Error; e != nil {
		return nil, e
	}
	if pending {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	for i := range views {
		v := &views[i]
		var p nativeIndexPublication
		if e := documentScope(tx, s).Take(&p, "policy_id=?", v.Policy.ID).Error; e != nil {
			return nil, structureNotFound(e)
		}
		if p.CorpusID != c.ID {
			return nil, types.ErrCareerConflict
		}
		chunks, e := nativeIndexOriginalChunks(*v)
		if e != nil {
			return nil, e
		}
		if _, e = nativeIndexReplay(tx, s, v, p, chunks); e != nil {
			return nil, e
		}
	}
	return &c, nil
}

func nativeIndexCitations(views []types.CareerNativeAuthorizedSource, matches []postgres.PrivateKeywordMatch) ([]types.CareerNativeIndexHit, error) {
	result := make([]types.CareerNativeIndexHit, len(matches))
	for _, v := range views {
		ranges := []types.CareerStructureEvidenceInput{}
		positions := []int{}
		for i, m := range matches {
			if m.PolicyID == v.Policy.ID {
				ranges = append(ranges, types.CareerStructureEvidenceInput{Start: int(m.Start), End: int(m.End)})
				positions = append(positions, i)
			}
		}
		if len(ranges) == 0 {
			continue
		}
		evidence, e := careerstructure.LocateEvidence(v.Source.Basis, v.Source.Text, v.Source.Blocks, ranges)
		if e != nil {
			return nil, types.ErrCareerNativeIndexUnavailable
		}
		for i, position := range positions {
			m := matches[position]
			if evidence[i].Quote != m.Quote {
				return nil, types.ErrCareerNativeIndexUnavailable
			}
			result[position] = types.CareerNativeIndexHit{PolicyID: v.Policy.ID, Generation: v.Policy.Generation, Source: v.Source.Basis, Evidence: evidence[i], Score: m.Score}
		}
	}
	return result, nil
}
