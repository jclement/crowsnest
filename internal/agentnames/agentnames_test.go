package agentnames

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type memKV map[string]string

func (m memKV) GetKV(_ context.Context, key string) (string, error) { return m[key], nil }
func (m memKV) SetKV(_ context.Context, key, value string) error    { m[key] = value; return nil }

func TestSetAndAll(t *testing.T) {
	ctx := context.Background()
	kv := memKV{}
	if _, err := Set(ctx, kv, "lead-crowsnest", "  Bob  "); err != nil {
		t.Fatal(err)
	}
	if _, err := Set(ctx, kv, "job-12", "Ann"); err != nil {
		t.Fatal(err)
	}
	if got := All(ctx, kv); got["lead-crowsnest"] != "Bob" || got["job-12"] != "Ann" || len(got) != 2 {
		t.Fatalf("names %v", got)
	}
	if _, err := Set(ctx, kv, "job-12", ""); err != nil || Of(ctx, kv, "job-12") != "" {
		t.Fatalf("clearing: %v", err)
	}
	for _, bad := range [][2]string{{"rm -rf", "Bob"}, {"lead-x", "<script>"}, {"lead-x", strings.Repeat("a", 30)}} {
		if _, err := Set(ctx, kv, bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q %q accepted", bad[0], bad[1])
		}
	}
}

func TestIntroduce(t *testing.T) {
	for _, c := range [][3]string{
		{"Bob", "Your deployment is complete.", "Bob here, your deployment is complete."},
		{"Bob", "Bob here, done.", "Bob here, done."},
		{"Bob", "CI is green.", "Bob here, CI is green."},
		{"Bob", "I fixed it.", "Bob here, I fixed it."},
		{"", "Done.", "Done."},
	} {
		if got := Introduce(c[0], c[1]); got != c[2] {
			t.Errorf("Introduce(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestMentions(t *testing.T) {
	names := map[string]string{"lead-crowsnest": "Bob", "job-12": "Ann", "job-14": "ann"}
	if got := Mentions("ask bob how the deploy went", names); !strings.Contains(got, `"Bob" is lead-crowsnest (the lead of project crowsnest)`) {
		t.Errorf("one match: %q", got)
	}
	got := Mentions("Ann, are you done?", names)
	if !strings.Contains(got, "more than one agent") || !strings.Contains(got, "job-12 (job j_12)") || !strings.Contains(got, "job-14 (job j_14)") || !strings.Contains(got, "ask which one") {
		t.Errorf("an ambiguous name: %q", got)
	}
	if got := Mentions("Bobby tables and an annual report", names); got != "" {
		t.Errorf("parts of words matched: %q", got)
	}
}
