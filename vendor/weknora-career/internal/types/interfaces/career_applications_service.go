package interfaces

// Same operations as storage; Create/CreateItem accept raw canonical UUID keys,
// validate and hash them before storage. Ownership is always context-derived.
type CareerApplicationService interface{ CareerApplicationRepository }
