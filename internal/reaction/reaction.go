// Package reaction holds the domain rules for article reactions.
package reaction

import (
	"errors"
	"strings"
)

// Types is the fixed, ordered set of reaction types.
var Types = []string{"like", "love", "fire", "clap"}

var (
	ErrInvalidType      = errors.New("invalid reaction type")
	ErrInvalidDelta     = errors.New("delta must be 1 or -1")
	ErrInvalidArticleID = errors.New("invalid page id")
)

// Counts maps every reaction type to its count.
type Counts map[string]int64

// ValidType reports whether t is a known reaction type.
func ValidType(t string) bool {
	for _, k := range Types {
		if k == t {
			return true
		}
	}
	return false
}

// ValidDelta reports whether d is an allowed increment.
func ValidDelta(d int) bool { return d == 1 || d == -1 }

// Complete returns a copy of c containing every type (missing ones are 0) and
// no unknown keys.
func Complete(c Counts) Counts {
	out := make(Counts, len(Types))
	for _, t := range Types {
		out[t] = c[t]
	}
	return out
}

// NormalizeArticleID validates a Notion page id (32 hex chars, or the
// 8-4-4-4-12 hyphenated UUID form) and returns the canonical lowercase,
// hyphen-free form so both spellings share one counter.
func NormalizeArticleID(id string) (string, error) {
	s := id
	if len(s) == 36 {
		if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
			return "", ErrInvalidArticleID
		}
		s = strings.ReplaceAll(s, "-", "")
	}
	if len(s) != 32 {
		return "", ErrInvalidArticleID
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return "", ErrInvalidArticleID
		}
	}
	return strings.ToLower(s), nil
}
