package careeropenviking

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// Observation describes successive remote reads, not an atomic snapshot or a
// purge/authorization certificate. The durable caller must still fence source,
// consent, generation, recipient and in-flight writes before accepting it.
type Observation struct {
	ContentState   string // unknown | absent | matching | different
	MetadataState  string // unknown | absent | present
	RetrievalState string // unknown | absent | visible; not raw vector-store absence
}

// Observe reconciles an unknown write without resending content or issuing an
// embedding query. Never use empty semantic top-k results as deletion proof:
// this lookup filters the exact immutable file URI with no query text.
func (c *Client) Observe(ctx context.Context, scope types.CareerScope, ref Ref, expectedContentSHA256 string) (*Observation, error) {
	who, uri, e := bound(scope, ref)
	if e != nil || len(expectedContentSHA256) != 64 {
		return nil, ErrInvalid
	}
	decoded, hashError := hex.DecodeString(expectedContentSHA256)
	if hashError != nil || len(decoded) != 32 || strings.ToLower(expectedContentSHA256) != expectedContentSHA256 {
		return nil, ErrInvalid
	}
	out := &Observation{ContentState: "unknown", MetadataState: "unknown", RetrievalState: "unknown"}
	content, e := c.Read(ctx, scope, ref)
	switch {
	case errors.Is(e, ErrNotFound):
		out.ContentState = "absent"
	case e != nil:
		return out, e
	case digest(content) == expectedContentSHA256:
		out.ContentState = "matching"
	default:
		out.ContentState = "different"
	}
	if e = c.Stat(ctx, scope, ref); errors.Is(e, ErrNotFound) {
		out.MetadataState = "absent"
	} else if e != nil {
		return out, e
	} else {
		out.MetadataState = "present"
	}
	return c.observeRetrieval(ctx, who, uri, ref, out)
}

func (c *Client) observeRetrieval(ctx context.Context, who identity, uri string, ref Ref, out *Observation) (*Observation, error) {
	hits, e := c.find(ctx, who, uri, "", 2)
	if e != nil {
		return out, e
	}
	out.RetrievalState = "absent"
	for _, hit := range hits {
		if hit.Ref != ref {
			out.RetrievalState = "unknown"
			return out, ErrProtocol
		}
		out.RetrievalState = "visible"
	}
	return out, nil
}
