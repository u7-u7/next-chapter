package types

import (
	"errors"
	"time"
)

const (
	CareerApplicationsMaxRecords = 500
	CareerApplicationMaxItems    = 200
	CareerApplicationMaxHistory  = 2000
	CareerApplicationMaxReceipts = 10000
)

var ErrCareerApplicationInvalid = errors.New("invalid private application record")
var ErrCareerApplicationLimit = errors.New("private application capacity exceeded")

// All application data is manually entered, not verified external activity.
type CareerApplicationFields struct {
	Company   string     `json:"company"`
	Role      string     `json:"role"`
	City      string     `json:"city"`
	Notes     string     `json:"notes"`
	Stage     string     `json:"stage"`
	AppliedAt *time.Time `json:"applied_at"`
}
type CareerApplication struct {
	ID                      string `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID                uint64 `json:"-"`
	SubjectID               string `json:"-"`
	CareerApplicationFields `gorm:"embedded"`
	Revision                int64     `json:"revision"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

func (CareerApplication) TableName() string { return "career_applications" }

type CareerInterviewFields struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Timezone string    `json:"timezone"`
	Location string    `json:"location"`
	Status   string    `json:"status"`
}
type CareerOfferFields struct {
	Details  string     `json:"details"`
	Deadline *time.Time `json:"deadline"`
	Status   string     `json:"status"`
}
type CareerTodoFields struct {
	DueAt  *time.Time `json:"due_at"`
	Status string     `json:"status"`
}

// Exactly the matching kind object must be nonnil. Kind cannot change on update.
type CareerApplicationItemFields struct {
	Kind      string                 `json:"kind"`
	Title     string                 `json:"title"`
	Notes     string                 `json:"notes"`
	Interview *CareerInterviewFields `json:"interview" gorm:"serializer:json;type:jsonb"`
	Offer     *CareerOfferFields     `json:"offer" gorm:"serializer:json;type:jsonb"`
	Todo      *CareerTodoFields      `json:"todo" gorm:"serializer:json;type:jsonb"`
}
type CareerApplicationItem struct {
	ID                          string `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID                    uint64 `json:"-"`
	SubjectID                   string `json:"-"`
	ApplicationID               string `json:"application_id" gorm:"type:uuid"`
	CareerApplicationItemFields `gorm:"embedded"`
	Revision                    int64     `json:"revision"`
	CreatedAt                   time.Time `json:"created_at"`
	UpdatedAt                   time.Time `json:"updated_at"`
}

func (CareerApplicationItem) TableName() string { return "career_application_items" }

// No titles/notes/details or content snapshots in history: event facts only.
type CareerApplicationEvent struct {
	ID            string    `json:"id" gorm:"type:uuid;primaryKey"`
	TenantID      uint64    `json:"-"`
	SubjectID     string    `json:"-"`
	ApplicationID string    `json:"application_id" gorm:"type:uuid"`
	ItemID        *string   `json:"item_id" gorm:"type:uuid"`
	Entity        string    `json:"entity"`
	Action        string    `json:"action"`
	Kind          string    `json:"kind"`
	Revision      int64     `json:"revision"`
	FromState     string    `json:"from_state"`
	ToState       string    `json:"to_state"`
	CreatedAt     time.Time `json:"created_at"`
}

func (CareerApplicationEvent) TableName() string { return "career_application_events" }

type CareerApplicationReceipt struct {
	TenantID      uint64 `gorm:"primaryKey"`
	SubjectID     string `gorm:"primaryKey"`
	RequestKey    string `gorm:"primaryKey"`
	Fingerprint   string
	Operation     string
	ApplicationID *string `gorm:"type:uuid"`
	ItemID        *string `gorm:"type:uuid"`
}

func (CareerApplicationReceipt) TableName() string { return "career_application_receipts" }
