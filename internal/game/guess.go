package game

import (
	"strings"
	"unicode"
)

// NormalizeGuess lowercases and trims a guess and collapses internal whitespace.
func NormalizeGuess(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
}

// MaxTypoDistance returns the edit distance tolerated for a normalized guess of
// the given rune length. Short words require an exact match to avoid accidental
// wins; longer words tolerate proportionally more typos.
func MaxTypoDistance(runeLen int) int {
	switch {
	case runeLen < 4:
		return 0
	case runeLen < 9:
		return 1
	default:
		return 2
	}
}

// Levenshtein computes the rune-based edit distance between a and b, treating
// an adjacent transposition as a single edit (optimal string alignment).
func Levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	// d[i][j] is distance between first i runes of a and first j runes of b.
	d := make([][]int, len(ar)+1)
	for i := range d {
		d[i] = make([]int, len(br)+1)
		d[i][0] = i
	}
	for j := 0; j <= len(br); j++ {
		d[0][j] = j
	}
	for i := 1; i <= len(ar); i++ {
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			best := d[i-1][j] + 1
			if v := d[i][j-1] + 1; v < best {
				best = v
			}
			if v := d[i-1][j-1] + cost; v < best {
				best = v
			}
			if i > 1 && j > 1 && ar[i-1] == br[j-2] && ar[i-2] == br[j-1] {
				if v := d[i-2][j-2] + 1; v < best {
					best = v
				}
			}
			d[i][j] = best
		}
	}
	return d[len(ar)][len(br)]
}

// GuessMatches reports whether a guess matches the secret word using trimmed,
// case-insensitive comparison with bounded typo tolerance.
func GuessMatches(guess, secret string) bool {
	g := NormalizeGuess(guess)
	s := NormalizeGuess(secret)
	if g == "" || s == "" {
		return false
	}
	if g == s {
		return true
	}
	sr := []rune(s)
	// Do not accept guesses whose length differs wildly; Levenshtein already
	// bounds this, but checking keeps short secrets safe.
	return Levenshtein(g, s) <= MaxTypoDistance(len(sr))
}
