package httpapi

import "testing"

func TestFTSMatchQueryQuotesPlainTerms(t *testing.T) {
	got := ftsMatchQuery(`notes "core"`)
	want := `"notes" AND """core"""`
	if got != want {
		t.Fatalf("ftsMatchQuery() = %q, want %q", got, want)
	}
}

func TestFTSMatchQueryEmpty(t *testing.T) {
	if got := ftsMatchQuery("  \n\t "); got != "" {
		t.Fatalf("ftsMatchQuery(empty) = %q, want empty", got)
	}
}
