package game

import "errors"

const (
	MinPlayers      = 3
	ArtistsPerRound = 2
	RoleArtist      = "artist"
	RoleGuesser     = "guesser"
)

var ErrNotEnoughPlayers = errors.New("need at least 3 players (2 artists + 1 guesser)")

// AssignRoles picks ArtistsPerRound artists for the given 1-based round number
// and assigns everyone else as a guesser. The starting offset advances by
// ArtistsPerRound each round, so with rotation every player takes a turn in
// both roles.
func AssignRoles(playerIDs []string, round int) (artists, guessers []string, err error) {
	n := len(playerIDs)
	if n < MinPlayers {
		return nil, nil, ErrNotEnoughPlayers
	}
	if round < 1 {
		round = 1
	}
	start := ((round - 1) * ArtistsPerRound) % n
	artistSet := make(map[string]bool, ArtistsPerRound)
	for i := 0; i < ArtistsPerRound; i++ {
		id := playerIDs[(start+i)%n]
		artistSet[id] = true
		artists = append(artists, id)
	}
	for _, id := range playerIDs {
		if !artistSet[id] {
			guessers = append(guessers, id)
		}
	}
	return artists, guessers, nil
}
