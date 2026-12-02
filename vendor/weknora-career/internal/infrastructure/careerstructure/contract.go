// Package careerstructure provides bounded, local literal candidate rules and
// exact-source evidence validation. It does not verify credentials, infer skill
// proficiency, call models or write to native KB/index/storage. Source strings
// and quotes remain untrusted plain text, not safe rendered HTML/Markdown.
package careerstructure

import (
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
)

var (
	ErrInvalidInput = errors.New("invalid structured review input")
	ErrInvalidBasis = errors.New("invalid immutable structured review basis")
	ErrLimit        = errors.New("structured review resource limit exceeded")
)

type Result struct {
	Claims      []types.CareerStructureClaim      `json:"claims"`
	Diagnostics []types.CareerStructureDiagnostic `json:"diagnostics"`
}

// Generator and Reviewer document the pure engine signatures. The repository
// must recheck ownership/current membership and immutable source/run binding.
// Neither a successful result nor a source-literal claim verifies facts.
type Generator func(types.CareerStructureBasis, string, []types.SourceBlock) (*Result, error)
type Reviewer func([]types.CareerStructureClaim, []types.CareerStructureClaimInput, types.CareerStructureBasis, string, []types.SourceBlock) (*Result, error)
