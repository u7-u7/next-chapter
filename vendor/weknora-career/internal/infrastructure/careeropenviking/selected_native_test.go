//go:build career_openviking

package careeropenviking

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// Real filter behavior, not an assertion that synthetic vectors rank human
// relevance correctly. A third same-owner file must not enter selected results.
func TestOpenVikingNativeSelectedRefs(t *testing.T) {
	address, key := os.Getenv("CAREER_OPENVIKING_TEST_URL"), os.Getenv("CAREER_OPENVIKING_TEST_KEY")
	if address == "" || key == "" {
		t.Fatal("explicit isolated OpenViking test configuration required")
	}
	c, e := New(address, key, 30*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(c.Close)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	scope := types.CareerScope{TenantID: uint64(time.Now().UnixMicro()), SubjectID: "web_user:synthetic-selected-" + uuid.NewString()}
	refs := make([]Ref, 3)
	query := "QAOV selected synthetic practice and verification"
	for i := range refs {
		ref := Ref{MemoryID: uuid.NewString(), Revision: 2, Generation: uuid.NewString()}
		refs[i] = ref
		t.Cleanup(func() {
			cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
			defer done()
			if e := c.Delete(cleanup, scope, ref); e != nil && !errors.Is(e, ErrNotFound) {
				t.Errorf("selected canary cleanup incomplete: %v", e)
			}
		})
		memory := confirmedMemory()
		memory.ID = ref.MemoryID
		memory.Content = query + " " + uuid.NewString()
		if e = c.Write(ctx, scope, ref, memory); e != nil {
			t.Fatal(e)
		}
	}
	all, e := c.Find(ctx, scope, query, 5)
	if e != nil || len(all) != 3 {
		t.Fatalf("baseline same-owner corpus count=%d error=%v", len(all), e)
	}
	before := nativeEmbeddingCount(t)
	one, e := c.FindSelected(ctx, scope, refs[:1], query, 5)
	if e != nil || len(one) != 1 || one[0].Ref != refs[0] {
		t.Fatalf("single selected count=%d error=%v", len(one), e)
	}
	two, e := c.FindSelected(ctx, scope, refs[:2], query, 5)
	if e != nil || len(two) != 2 {
		t.Fatalf("multiple selected count=%d error=%v", len(two), e)
	}
	seen := map[Ref]bool{}
	for _, hit := range two {
		seen[hit.Ref] = true
	}
	if !seen[refs[0]] || !seen[refs[1]] || seen[refs[2]] {
		t.Fatal("selection boundary lost")
	}
	if after := nativeEmbeddingCount(t); after-before != 2 {
		t.Fatalf("selected single-request embedding delta=%d want2", after-before)
	}
}
