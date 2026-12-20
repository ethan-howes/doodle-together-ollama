package game

import "testing"

func TestGuessMatches(t *testing.T) {
	tests := []struct {
		name   string
		guess  string
		secret string
		want   bool
	}{
		{"exact", "pizza", "pizza", true},
		{"case and whitespace", "  PiZzA  ", "pizza", true},
		{"one typo medium word", "piza", "pizza", true},
		{"transposition medium word", "pizaz", "pizza", true},
		{"two typos medium word rejected", "pixxa", "pizza", false},
		{"short word exact only", "owl", "owl", true},
		{"short word typo rejected", "owk", "owl", false},
		{"wrong word", "burger", "pizza", false},
		{"empty guess", "   ", "pizza", false},
		{"empty secret", "pizza", "", false},
		{"long word two typos", "watreemlon", "watermelon", true},
		{"extra letters", "pizzaaa", "pizza", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := GuessMatches(tc.guess, tc.secret); got != tc.want {
				t.Errorf("GuessMatches(%q, %q) = %v, want %v", tc.guess, tc.secret, got, tc.want)
			}
		})
	}
}

func TestLevenshtein(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "", 3},
		{"kitten", "sitting", 3},
		{"pizza", "piza", 1},
		{"a", "b", 1},
	}
	for _, tc := range tests {
		if got := Levenshtein(tc.a, tc.b); got != tc.want {
			t.Errorf("Levenshtein(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestScoreDelta(t *testing.T) {
	win := ScoreDelta(true, "g1", []string{"a1", "a2"})
	if win["g1"] != GuesserWinPoints || win["a1"] != ArtistWinPoints || win["a2"] != ArtistWinPoints {
		t.Fatalf("unexpected win delta: %#v", win)
	}
	loss := ScoreDelta(false, "g1", []string{"a1", "a2"})
	if len(loss) != 0 {
		t.Fatalf("expected no points on loss, got %#v", loss)
	}
	scores := map[string]int{"g1": 5}
	ApplyScore(scores, win)
	if scores["g1"] != 5+GuesserWinPoints || scores["a1"] != ArtistWinPoints {
		t.Fatalf("unexpected scores: %#v", scores)
	}
}

func TestAssignRolesRotation(t *testing.T) {
	_, _, err := AssignRoles([]string{"p1", "p2"}, 1)
	if err == nil {
		t.Fatal("expected error for fewer than 3 players")
	}

	players := []string{"p1", "p2", "p3"}
	seenArtist := map[string]bool{}
	seenGuesser := map[string]bool{}
	for round := 1; round <= 3; round++ {
		artists, guessers, err := AssignRoles(players, round)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if len(artists) != 2 || len(guessers) != 1 {
			t.Fatalf("round %d: artists=%v guessers=%v", round, artists, guessers)
		}
		for _, p := range artists {
			seenArtist[p] = true
		}
		for _, p := range guessers {
			seenGuesser[p] = true
		}
	}
	for _, p := range players {
		if !seenArtist[p] || !seenGuesser[p] {
			t.Errorf("player %s did not get both roles: artist=%v guesser=%v", p, seenArtist[p], seenGuesser[p])
		}
	}

	// Four players: artists must rotate in pairs and everyone guesses on some round.
	players4 := []string{"p1", "p2", "p3", "p4"}
	a1, _, _ := AssignRoles(players4, 1)
	a2, _, _ := AssignRoles(players4, 2)
	if a1[0] == a2[0] || a1[0] == a2[1] || a1[1] == a2[0] || a1[1] == a2[1] {
		t.Fatalf("expected disjoint artist pairs, got round1=%v round2=%v", a1, a2)
	}
}
