package types

// CareerApprovedPreview is a server-only reconstruction, not an HTTP DTO.
// It may contain private provenance in Groups: an export service must explicitly
// select claim Value only, never serialize the groups or version wholesale.
type CareerApprovedPreview struct {
	RewriteDocument *CareerApprovedRewriteDocument `json:"-"`
	Version         CareerApprovedComposition      `json:"-"`
	Groups          []CareerCompositionGroup       `json:"-"`
	BlockOrder      []string                       `json:"-"`
}
