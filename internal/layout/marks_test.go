package layout

import (
	"context"
	"testing"

	"github.com/jclement/crowsnest/internal/store"
)

func TestMarksRoundTripAndBadOnesAreNoProof(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, ok, err := ReadMark(ctx, db, 7); ok || err != nil {
		t.Fatalf("no mark: %v %v", ok, err)
	}
	if err := WriteMark(ctx, db, 7, Mark{Path: "/w/job-7", Branch: "job/7-x"}); err != nil {
		t.Fatal(err)
	}
	if mark, ok, err := ReadMark(ctx, db, 7); !ok || err != nil || mark.Path != "/w/job-7" || mark.Branch != "job/7-x" {
		t.Fatalf("read back %+v %v %v", mark, ok, err)
	}
	if err := WriteMark(ctx, db, 8, Mark{Path: "/w/job-8"}); err == nil {
		t.Fatal("a mark without a branch was written")
	}
	for _, raw := range []string{"not json", `{"path":"/w"}`} {
		_ = db.SetKV(ctx, MarkKey(9), raw)
		if _, ok, err := ReadMark(ctx, db, 9); ok || err != nil {
			t.Fatalf("%q read as a mark", raw)
		}
	}
	// A restore drops every layout.* key, the marks with them.
	if _, err := db.DeleteKVPrefix(ctx, KVPrefix); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ReadMark(ctx, db, 7); ok {
		t.Fatal("a mark survived the restore's drop")
	}
}
