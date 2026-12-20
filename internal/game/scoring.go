package game

const (
	GuesserWinPoints = 2
	ArtistWinPoints  = 1
)

// ScoreDelta computes score changes for a finished round. On a win the correct
// guesser and every artist gain points; on a loss nobody scores.
func ScoreDelta(win bool, correctGuesserID string, artistIDs []string) map[string]int {
	delta := make(map[string]int)
	if !win {
		return delta
	}
	if correctGuesserID != "" {
		delta[correctGuesserID] += GuesserWinPoints
	}
	for _, id := range artistIDs {
		if id != "" {
			delta[id] += ArtistWinPoints
		}
	}
	return delta
}

// ApplyScore adds a score delta to an existing scoreboard.
func ApplyScore(scores map[string]int, delta map[string]int) {
	for id, pts := range delta {
		scores[id] += pts
	}
}
