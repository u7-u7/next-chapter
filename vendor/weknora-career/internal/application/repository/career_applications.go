package repository

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type careerApplicationRepository struct{ db *gorm.DB }

func NewCareerApplicationRepository(db *gorm.DB) interfaces.CareerApplicationRepository {
	return &careerApplicationRepository{db}
}
func (r *careerApplicationRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerCompositionRepository{r.db}).transaction(ctx, fn)
}
func applicationPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerApplicationInvalid
	}
	return nil
}
func applicationFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerApplication, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	v := &types.CareerApplication{}
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(v).Error
	if e != nil {
		return nil, structureNotFound(e)
	}
	applicationUTC(v)
	return v, nil
}
func applicationItemFind(tx *gorm.DB, s types.CareerScope, app, id string) (*types.CareerApplicationItem, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	v := &types.CareerApplicationItem{}
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND application_id=?", id, app).Take(v).Error
	if e != nil {
		return nil, structureNotFound(e)
	}
	v.CreatedAt = v.CreatedAt.UTC()
	v.UpdatedAt = v.UpdatedAt.UTC()
	return v, nil
}
func applicationUTC(v *types.CareerApplication) {
	v.CreatedAt = v.CreatedAt.UTC()
	v.UpdatedAt = v.UpdatedAt.UTC()
	if v.AppliedAt != nil {
		t := v.AppliedAt.UTC()
		v.AppliedAt = &t
	}
}
func applicationFingerprint(operation, app string, fields any) (string, error) {
	b, e := json.Marshal(struct {
		Operation string
		Parent    string
		Fields    any
	}{operation, app, fields})
	if e != nil {
		return "", types.ErrCareerApplicationInvalid
	}
	return structureDigest(string(b)), nil
}
func applicationReceipt(tx *gorm.DB, s types.CareerScope, key, fp, operation string) (*types.CareerApplicationReceipt, error) {
	if !validExtractionDigest(key) {
		return nil, types.ErrCareerApplicationInvalid
	}
	var v types.CareerApplicationReceipt
	e := documentScope(tx, s).Where("request_key=?", key).Take(&v).Error
	if e == nil {
		if v.Fingerprint == "" || v.ApplicationID == nil {
			return nil, types.ErrCareerNotFound
		}
		if v.Fingerprint != fp || v.Operation != operation {
			return nil, types.ErrCareerConflict
		}
		return &v, nil
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, e
	}
	var n int64
	if e = documentScope(tx, s).Model(&types.CareerApplicationReceipt{}).Count(&n).Error; e != nil {
		return nil, e
	}
	if n >= types.CareerApplicationMaxReceipts {
		return nil, types.ErrCareerApplicationLimit
	}
	return nil, nil
}
func applicationEvent(tx *gorm.DB, s types.CareerScope, app string, item *string, entity, action, kind string, revision int64, from, to string) error {
	var n int64
	if e := documentScope(tx, s).Model(&types.CareerApplicationEvent{}).Where("application_id=?", app).Count(&n).Error; e != nil {
		return e
	}
	// Privacy deletion stays available at the normal history ceiling. Since
	// create/update stop there and at most 200 active items remain, legitimate
	// deletion events add at most 200 rows before only aggregate deletion remains.
	if action != "deleted" && n >= types.CareerApplicationMaxHistory {
		return types.ErrCareerApplicationLimit
	}
	return tx.Create(&types.CareerApplicationEvent{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, ApplicationID: app, ItemID: item, Entity: entity, Action: action, Kind: kind, Revision: revision, FromState: from, ToState: to, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}).Error
}
func (r *careerApplicationRepository) List(ctx context.Context, stage string, limit, offset int) (out []*types.CareerApplication, total int64, err error) {
	if e := applicationPage(limit, offset); e != nil {
		return nil, 0, e
	}
	if stage != "" && !types.ApplicationStageValid(stage) {
		return nil, 0, types.ErrCareerApplicationInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := func() *gorm.DB {
			v := documentScope(tx, s).Model(&types.CareerApplication{})
			if stage != "" {
				v = v.Where("stage=?", stage)
			}
			return v
		}
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		out = []*types.CareerApplication{}
		if e := q().Order("updated_at DESC,id DESC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for _, v := range out {
			applicationUTC(v)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return
}
func (r *careerApplicationRepository) Get(ctx context.Context, id string) (out *types.CareerApplication, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error { out, err = applicationFind(tx, s, id); return err })
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerApplicationRepository) Create(ctx context.Context, in types.CareerApplicationFields, key string) (out *types.CareerApplication, err error) {
	in, err = types.NormalizeApplicationFields(in)
	if err != nil {
		return nil, err
	}
	fp, err := applicationFingerprint("application", "", in)
	if err != nil {
		return nil, err
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		receipt, e := applicationReceipt(tx, s, key, fp, "application")
		if e != nil {
			return e
		}
		if receipt != nil {
			out, e = applicationFind(tx, s, *receipt.ApplicationID)
			return e
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerApplication{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= types.CareerApplicationsMaxRecords {
			return types.ErrCareerApplicationLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		out = &types.CareerApplication{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, CareerApplicationFields: in, Revision: 1, CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(out).Error; e != nil {
			return e
		}
		if e = applicationEvent(tx, s, out.ID, nil, "application", "created", "", 1, "", in.Stage); e != nil {
			return e
		}
		return tx.Create(&types.CareerApplicationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, Fingerprint: fp, Operation: "application", ApplicationID: &out.ID}).Error
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerApplicationRepository) Update(ctx context.Context, id string, expected int64, in types.CareerApplicationFields) (out *types.CareerApplication, err error) {
	in, err = types.NormalizeApplicationFields(in)
	if err != nil {
		return nil, err
	}
	if expected < 1 || expected == int64(^uint64(0)>>1) {
		return nil, types.ErrCareerApplicationInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		prior, e := applicationFind(tx, s, id)
		if e != nil {
			return e
		}
		if prior.Revision != expected {
			return types.ErrCareerConflict
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		result := documentScope(tx, s).Model(&types.CareerApplication{}).Where("id=? AND revision=?", id, expected).Updates(map[string]any{"company": in.Company, "role": in.Role, "city": in.City, "notes": in.Notes, "stage": in.Stage, "applied_at": in.AppliedAt, "revision": expected + 1, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		if e = applicationEvent(tx, s, id, nil, "application", "updated", "", expected+1, prior.Stage, in.Stage); e != nil {
			return e
		}
		out, e = applicationFind(tx, s, id)
		return e
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerApplicationRepository) Delete(ctx context.Context, id string, expected int64) error {
	if expected < 1 {
		return types.ErrCareerApplicationInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := applicationFind(tx, s, id)
		if e != nil {
			return e
		}
		if v.Revision != expected {
			return types.ErrCareerConflict
		}
		res := documentScope(tx, s).Where("id=? AND revision=?", id, expected).Delete(&types.CareerApplication{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
}
func (r *careerApplicationRepository) ListItems(ctx context.Context, app string, limit, offset int) (out []*types.CareerApplicationItem, total int64, err error) {
	if e := applicationPage(limit, offset); e != nil {
		return nil, 0, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := applicationFind(tx, s, app); e != nil {
			return e
		}
		q := func() *gorm.DB {
			return documentScope(tx, s).Model(&types.CareerApplicationItem{}).Where("application_id=?", app)
		}
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		out = []*types.CareerApplicationItem{}
		if e := q().Order("updated_at DESC,id DESC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for _, v := range out {
			v.CreatedAt = v.CreatedAt.UTC()
			v.UpdatedAt = v.UpdatedAt.UTC()
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return
}
func (r *careerApplicationRepository) GetItem(ctx context.Context, app, id string) (out *types.CareerApplicationItem, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := applicationFind(tx, s, app); e != nil {
			return e
		}
		out, err = applicationItemFind(tx, s, app, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerApplicationRepository) CreateItem(ctx context.Context, app string, in types.CareerApplicationItemFields, key string) (out *types.CareerApplicationItem, err error) {
	in, err = types.NormalizeApplicationItemFields(in)
	if err != nil {
		return nil, err
	}
	fp, err := applicationFingerprint("item", app, in)
	if err != nil {
		return nil, err
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := applicationFind(tx, s, app); e != nil {
			return e
		}
		receipt, e := applicationReceipt(tx, s, key, fp, "item")
		if e != nil {
			return e
		}
		if receipt != nil {
			if receipt.ItemID == nil || *receipt.ApplicationID != app {
				return types.ErrCareerConflict
			}
			out, e = applicationItemFind(tx, s, app, *receipt.ItemID)
			return e
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerApplicationItem{}).Where("application_id=?", app).Count(&n).Error; e != nil {
			return e
		}
		if n >= types.CareerApplicationMaxItems {
			return types.ErrCareerApplicationLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		out = &types.CareerApplicationItem{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, ApplicationID: app, CareerApplicationItemFields: in, Revision: 1, CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(out).Error; e != nil {
			return e
		}
		if e = applicationEvent(tx, s, app, &out.ID, "item", "created", in.Kind, 1, "", types.ApplicationItemState(in)); e != nil {
			return e
		}
		return tx.Create(&types.CareerApplicationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, Fingerprint: fp, Operation: "item", ApplicationID: &out.ApplicationID, ItemID: &out.ID}).Error
	})
	if err != nil {
		return nil, err
	}
	return
}
func applicationJSON(v any) any {
	b, _ := json.Marshal(v)
	if string(b) == "null" {
		return nil
	}
	return string(b)
}
func (r *careerApplicationRepository) UpdateItem(ctx context.Context, app, id string, expected int64, in types.CareerApplicationItemFields) (out *types.CareerApplicationItem, err error) {
	in, err = types.NormalizeApplicationItemFields(in)
	if err != nil {
		return nil, err
	}
	if expected < 1 || expected == int64(^uint64(0)>>1) {
		return nil, types.ErrCareerApplicationInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := applicationFind(tx, s, app); e != nil {
			return e
		}
		prior, e := applicationItemFind(tx, s, app, id)
		if e != nil {
			return e
		}
		if prior.Revision != expected {
			return types.ErrCareerConflict
		}
		if prior.Kind != in.Kind {
			return types.ErrCareerApplicationInvalid
		}
		result := documentScope(tx, s).Model(&types.CareerApplicationItem{}).Where("id=? AND application_id=? AND revision=?", id, app, expected).Updates(map[string]any{"title": in.Title, "notes": in.Notes, "interview": applicationJSON(in.Interview), "offer": applicationJSON(in.Offer), "todo": applicationJSON(in.Todo), "revision": expected + 1, "updated_at": time.Now().UTC().Truncate(time.Microsecond)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		if e = applicationEvent(tx, s, app, &id, "item", "updated", in.Kind, expected+1, types.ApplicationItemState(prior.CareerApplicationItemFields), types.ApplicationItemState(in)); e != nil {
			return e
		}
		out, e = applicationItemFind(tx, s, app, id)
		return e
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerApplicationRepository) DeleteItem(ctx context.Context, app, id string, expected int64) error {
	if expected < 1 {
		return types.ErrCareerApplicationInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := applicationFind(tx, s, app); e != nil {
			return e
		}
		v, e := applicationItemFind(tx, s, app, id)
		if e != nil {
			return e
		}
		if v.Revision != expected {
			return types.ErrCareerConflict
		}
		if e = applicationEvent(tx, s, app, &id, "item", "deleted", v.Kind, v.Revision, types.ApplicationItemState(v.CareerApplicationItemFields), ""); e != nil {
			return e
		}
		res := documentScope(tx, s).Where("id=? AND application_id=? AND revision=?", id, app, expected).Delete(&types.CareerApplicationItem{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
}
func (r *careerApplicationRepository) History(ctx context.Context, app string, limit, offset int) (out []*types.CareerApplicationEvent, total int64, err error) {
	if e := applicationPage(limit, offset); e != nil {
		return nil, 0, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := applicationFind(tx, s, app); e != nil {
			return e
		}
		q := func() *gorm.DB {
			return documentScope(tx, s).Model(&types.CareerApplicationEvent{}).Where("application_id=?", app)
		}
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		out = []*types.CareerApplicationEvent{}
		if e := q().Order("created_at ASC,id ASC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for _, v := range out {
			v.CreatedAt = v.CreatedAt.UTC()
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return
}
