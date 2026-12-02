package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var ErrCareerCredentialInvalid = errors.New("invalid private model credential")
var ErrCareerCredentialUnavailable = errors.New("private model credential unavailable")

const CareerCredentialMaxModels = 192

// Internal provenance, never a key or an HTTP credential digest. Keep this
// encoding identical for existing chat consent and new embedding admission.
func CareerCredentialBindingFor(s CareerScope, model string, revision int64, mode string) string {
	if revision == 0 {
		return ""
	}
	raw, _ := json.Marshal([]any{s.TenantID, s.SubjectID, model, revision, mode})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

type CareerCredentialState struct {
	ModelID   string    `json:"model_id"`
	Revision  int64     `json:"revision"`
	Mode      string    `json:"mode"`
	UpdatedAt time.Time `json:"updated_at"`
}
type CareerCredentialWrite struct {
	ExpectedRevision int64  `json:"expected_revision"`
	Mode             string `json:"mode"`
	APIKey           string `json:"api_key"`
}

func (CareerCredentialWrite) String() string               { return "private credential write [redacted]" }
func (CareerCredentialWrite) GoString() string             { return "private credential write [redacted]" }
func (CareerCredentialWrite) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

// Material is internal and short-lived. Neither HTTP nor task payloads expose it.
type CareerCredentialMaterial struct {
	CareerCredentialState
	APIKey string `json:"-"`
}

func (CareerCredentialMaterial) String() string               { return "private credential material [redacted]" }
func (CareerCredentialMaterial) GoString() string             { return "private credential material [redacted]" }
func (CareerCredentialMaterial) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type CareerCredentialRecord struct {
	TenantID     uint64    `json:"-" gorm:"primaryKey"`
	SubjectID    string    `json:"-" gorm:"primaryKey"`
	ModelID      string    `json:"-" gorm:"primaryKey"`
	Revision     int64     `json:"-"`
	Mode         string    `json:"-"`
	EncryptedKey []byte    `json:"-"`
	CreatedAt    time.Time `json:"-"`
	UpdatedAt    time.Time `json:"-"`
}

func (CareerCredentialRecord) TableName() string { return "career_model_credentials" }
func (CareerCredentialRecord) String() string    { return "private credential record [redacted]" }
func (CareerCredentialRecord) GoString() string  { return "private credential record [redacted]" }

type CareerCredentialTarget struct {
	CareerCredentialState
	ModelType   ModelType `json:"model_type"`
	Provider    string    `json:"provider"`
	ModelName   string    `json:"model_name"`
	Destination string    `json:"destination"`
}
type CareerCredentialPage struct {
	EncryptionAvailable bool                     `json:"encryption_available"`
	Targets             []CareerCredentialTarget `json:"targets"`
	Stored              []CareerCredentialState  `json:"stored"`
}
