package reaction

import "testing"

func TestNormalizeArticleID(t *testing.T) {
	const hex = "0123456789abcdef0123456789ABCDEF"
	const want = "0123456789abcdef0123456789abcdef"
	valid := []string{hex, "01234567-89ab-cdef-0123-456789ABCDEF"}
	for _, in := range valid {
		got, err := NormalizeArticleID(in)
		if err != nil || got != want {
			t.Errorf("NormalizeArticleID(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	invalid := []string{
		"", "abc", hex + "0", hex[:31], "g123456789abcdef0123456789abcdef",
		"01234567-89ab-cdef-0123-456789ABCDE-", "0123456789abcdef-0123-456789abcdef00",
		"01234567_89ab_cdef_0123_456789abcdef", "../../etc/passwd",
		"01234567-89ab-cdef-0123-456789abcdeg",
	}
	for _, in := range invalid {
		if got, err := NormalizeArticleID(in); err == nil {
			t.Errorf("NormalizeArticleID(%q) = %q; want error", in, got)
		}
	}
}

func TestComplete(t *testing.T) {
	got := Complete(Counts{"like": 3, "bogus": 9})
	if len(got) != len(Types) || got["like"] != 3 || got["love"] != 0 {
		t.Errorf("Complete = %v", got)
	}
}
