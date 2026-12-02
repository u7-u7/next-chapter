package repository

import (
	"context"
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	domain "github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func igMemorySelections(c *types.CareerInterviewMemoryContext) []types.CareerInterviewMemorySelection {
	return contextSelections(c)
}
func igContextPrepared(tx *gorm.DB, s types.CareerScope, session string, p *domain.Prepared, selected []types.CareerInterviewMemorySelection) (*domain.Prepared, error) {
	c, e := careerInterviewMemoryContext(tx, s, session, selected)
	if e != nil {
		return nil, e
	}
	in := p.ModelInput()
	if c != nil && (len(c.Selected) > 0 || len(c.Historical) > 0) {
		in.MemoryContext = c
	} else {
		in.MemoryContext = nil
	}
	out, e := domain.Prepare(in)
	if e != nil {
		return nil, types.ErrCareerInterviewInvalid
	}
	return out, nil
}

// Current send policy: reconstruct all selected and published history, compare
// against frozen disclosure byte-for-byte, never update the old intent snapshot.
func igCurrentDisclosure(tx *gorm.DB, s types.CareerScope, session string, p *domain.Prepared, frozen *types.CareerInterviewDisclosureSnapshot) (*domain.Prepared, error) {
	if frozen == nil {
		return p, nil
	} // legacy protocol is not implicitly upgraded
	c, e := frozenInterviewContext(tx, s, session, frozen.ModelInput.MemoryContext)
	if e != nil {
		return nil, e
	}
	in := p.ModelInput()
	in.MemoryContext = c
	p, e = domain.Prepare(in)
	if e != nil {
		return nil, e
	}
	fresh, e := careerinterviewmodel.BuildDisclosure(p, frozen.CreatedAt)
	if e != nil {
		return nil, types.ErrCareerMemoryContextChanged
	}
	a, _ := json.Marshal(frozen)
	b, _ := json.Marshal(fresh)
	if string(a) != string(b) {
		return nil, types.ErrCareerMemoryContextChanged
	}
	return p, nil
}
func igFrozenMatches(i *types.CareerInterviewIntentRecord, d *types.CareerInterviewDisclosureSnapshot) bool {
	return d != nil && d.ProtocolVersion == types.CareerMemoryContextProtocolVersion && d.ModelInput.MemoryContext != nil && d.ModelInput.SessionRevision == i.SessionRevision && d.ModelInput.ExpectedNextSequence == i.ExpectedNextSequence && d.ModelInput.Operation == i.Operation && igHash(d.ModelInput) == i.PayloadDigest
}

// Historical read policy is independent of new-send eligibility. Do not invoke
// model lookup, Prepare, current context reconstruction or protocol migration.
func igReadRunAccess(tx *gorm.DB, r *types.CareerInterviewRunRecord) error {
	if r.ContextErasedAt != nil {
		return types.ErrCareerContextDeleted
	}
	// V1 historical reads use current active membership in Load, not the old
	// send-time membership/user epochs. Legacy igSource retains old behavior.
	frozen, e := careerLoadInterviewDisclosure(tx, igScope(r), r.IntentID)
	if e != nil {
		return e
	}
	if frozen == nil {
		_, _, e = igSource(tx, r, false)
		return e
	}
	if frozen.ModelInput.SessionRevision != r.SessionRevision || frozen.ModelInput.ExpectedNextSequence != r.ExpectedNextSequence || frozen.ModelInput.Operation != r.Operation || igHash(frozen.ModelInput) != r.PayloadDigest {
		return types.ErrCareerConflict
	}
	row, e := interviewFind(tx, igScope(r), r.SessionID)
	if e != nil {
		return e
	}
	_, _, e = interviewRead(tx, igScope(r), row)
	return e
}
func igFrozenIntentView(i *types.CareerInterviewIntentRecord, d *types.CareerInterviewDisclosureSnapshot) *types.CareerInterviewIntentView {
	return &types.CareerInterviewIntentView{ID: i.ID, SessionID: i.SessionID, ModelID: i.ModelID, Provider: i.Provider, ModelName: i.ModelName, Destination: i.Destination, ModelInput: d.ModelInput, Disclosure: d, PreviousRunID: i.PreviousRunID, ParentRunID: i.ParentRunID, DeliveryWarning: i.DeliveryWarning, CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Consumed: i.ConsumedAt != nil}
}
func (r *careerInterviewGenerationRepository) ListContextRuns(ctx context.Context, id string, limit, offset int) (out []types.CareerInterviewRunHistoryItem, total int64, err error) {
	out = []types.CareerInterviewRunHistoryItem{}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerInterviewInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		session, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = interviewRead(tx, s, session); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerInterviewRunRecord{}).Where("session_id=?", id)
		if e = q.Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerInterviewRunRecord
		if e = q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for idx := range rows {
			v := &rows[idx]
			if v.ContextErasedAt != nil {
				out = append(out, types.CareerInterviewRunHistoryItem{Kind: "tombstone", Tombstone: &types.CareerInterviewRunTombstone{ID: v.ID, Status: v.Status, Reason: "context_deleted", DeliveryMayHaveOccurred: v.SendConsumedAt != nil}})
				continue
			}
			if e = igReadRunAccess(tx, v); e != nil {
				return e
			}
			igPublic(v)
			out = append(out, types.CareerInterviewRunHistoryItem{Kind: "run", Run: v})
		}
		return nil
	})
	return
}
