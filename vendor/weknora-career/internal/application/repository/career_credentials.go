package repository

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"unicode"
	"unicode/utf8"
)

type careerCredentialRepository struct{ db *gorm.DB }

func NewCareerCredentialRepository(db *gorm.DB) interfaces.CareerCredentialRepository {
	return &careerCredentialRepository{db}
}
func (*careerCredentialRepository) EncryptionAvailable() bool { return len(utils.GetAESKey()) == 32 }
func credentialModelID(id string) bool {
	return id != "" && len(id) <= 256 && utf8.ValidString(id) && strings.TrimSpace(id) == id && strings.IndexFunc(id, unicode.IsControl) < 0
}
func credentialWriteValid(in types.CareerCredentialWrite) bool {
	if in.ExpectedRevision < 0 {
		return false
	}
	switch in.Mode {
	case "deployment", "blocked":
		return in.APIKey == ""
	case "personal":
		if len(in.APIKey) == 0 || len(in.APIKey) > 4096 {
			return false
		}
		for _, c := range in.APIKey {
			if c < 33 || c > 126 {
				return false
			}
		}
		return true
	}
	return false
}
func credentialState(row types.CareerCredentialRecord) types.CareerCredentialState {
	return types.CareerCredentialState{ModelID: row.ModelID, Revision: row.Revision, Mode: row.Mode, UpdatedAt: row.UpdatedAt}
}
func credentialRow(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerCredentialRecord, error) {
	var row types.CareerCredentialRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "model_id=?", id).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return &types.CareerCredentialRecord{ModelID: id, Mode: "deployment"}, nil
	}
	return &row, e
}

// Always encrypt, including strings resembling an encrypted prefix. The strict
// versioned envelope binds ciphertext to its owner, model and CAS revision.
func credentialAEAD() (cipher.AEAD, error) {
	key := utils.GetAESKey()
	if len(key) != 32 {
		return nil, types.ErrCareerCredentialUnavailable
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	a, e := cipher.NewGCM(block)
	if e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	return a, nil
}
func credentialAAD(s types.CareerScope, id string, revision int64) []byte {
	data, _ := json.Marshal([]any{"career-model-key/v1", s.TenantID, s.SubjectID, id, revision})
	return data
}
func sealCredential(s types.CareerScope, id string, revision int64, key string) ([]byte, error) {
	a, e := credentialAEAD()
	if e != nil {
		return nil, e
	}
	nonce := make([]byte, a.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	out := append([]byte{1}, nonce...)
	return a.Seal(out, nonce, []byte(key), credentialAAD(s, id, revision)), nil
}
func openCredential(s types.CareerScope, row *types.CareerCredentialRecord) (string, error) {
	a, e := credentialAEAD()
	if e != nil {
		return "", e
	}
	data := row.EncryptedKey
	if len(data) < 1+a.NonceSize()+a.Overhead() || data[0] != 1 {
		return "", types.ErrCareerCredentialUnavailable
	}
	out, e := a.Open(nil, data[1:1+a.NonceSize()], data[1+a.NonceSize():], credentialAAD(s, row.ModelID, row.Revision))
	if e != nil {
		return "", types.ErrCareerCredentialUnavailable
	}
	return string(out), nil
}
func (r *careerCredentialRepository) List(ctx context.Context) ([]types.CareerCredentialState, error) {
	out := []types.CareerCredentialState{}
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var rows []types.CareerCredentialRecord
		if e := documentScope(tx, s).Select("model_id", "revision", "mode", "updated_at").Order("model_id").Limit(types.CareerCredentialMaxModels).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			out = append(out, credentialState(row))
		}
		return nil
	})
	if e != nil {
		return nil, nativeIndexSafeError(ctx, e)
	}
	return out, nil
}
func (r *careerCredentialRepository) Put(ctx context.Context, id string, in types.CareerCredentialWrite) (*types.CareerCredentialState, error) {
	if !credentialModelID(id) || !credentialWriteValid(in) {
		return nil, types.ErrCareerCredentialInvalid
	}
	var out *types.CareerCredentialState
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := credentialRow(tx, s, id)
		if e != nil {
			return e
		}
		if row.Revision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		if row.Revision == 0 {
			var n int64
			if e = documentScope(tx, s).Model(&types.CareerCredentialRecord{}).Count(&n).Error; e != nil {
				return e
			}
			if n >= types.CareerCredentialMaxModels {
				return types.ErrCareerCredentialInvalid
			}
		}
		var encrypted []byte
		if in.Mode == "personal" {
			encrypted, e = sealCredential(s, id, row.Revision+1, in.APIKey)
			if e != nil {
				return e
			}
		}
		now, e := careerPreferenceTime(tx, row.UpdatedAt)
		if e != nil {
			return e
		}
		if row.Revision == 0 {
			row = &types.CareerCredentialRecord{TenantID: s.TenantID, SubjectID: s.SubjectID, ModelID: id, Revision: 1, Mode: in.Mode, EncryptedKey: encrypted, CreatedAt: now, UpdatedAt: now}
			e = tx.Create(row).Error
		} else {
			q := documentScope(tx, s).Model(&types.CareerCredentialRecord{}).Where("model_id=? AND revision=?", id, row.Revision).Updates(map[string]any{"revision": row.Revision + 1, "mode": in.Mode, "encrypted_key": encrypted, "updated_at": now})
			e = q.Error
			if e == nil && q.RowsAffected != 1 {
				return types.ErrCareerConflict
			}
			row.Revision++
			row.Mode = in.Mode
			row.UpdatedAt = now
		}
		if e != nil {
			return e
		}
		v := credentialState(*row)
		out = &v
		return nil
	})
	if e != nil {
		if errors.Is(e, types.ErrCareerCredentialInvalid) || errors.Is(e, types.ErrCareerCredentialUnavailable) {
			return nil, e
		}
		return nil, nativeIndexSafeError(ctx, e)
	}
	return out, nil
}
func (r *careerCredentialRepository) Resolve(ctx context.Context, id string) (*types.CareerCredentialMaterial, error) {
	if !credentialModelID(id) {
		return nil, types.ErrCareerCredentialInvalid
	}
	var out *types.CareerCredentialMaterial
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := credentialRow(tx, s, id)
		if e != nil {
			return e
		}
		out = &types.CareerCredentialMaterial{CareerCredentialState: credentialState(*row)}
		if row.Mode == "blocked" {
			return types.ErrCareerCredentialUnavailable
		}
		if row.Mode == "personal" {
			out.APIKey, e = openCredential(s, row)
		}
		return e
	})
	if e != nil {
		if errors.Is(e, types.ErrCareerCredentialUnavailable) {
			return nil, e
		}
		return nil, nativeIndexSafeError(ctx, e)
	}
	return out, nil
}
