package server

import "time"

// Point is a normalized canvas coordinate (0..1 in both axes).
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Incoming is the union of client-to-server WebSocket messages.
type Incoming struct {
	Type     string  `json:"type"`
	Room     string  `json:"room,omitempty"`
	Name     string  `json:"name,omitempty"`
	Token    string  `json:"token,omitempty"`
	Text     string  `json:"text,omitempty"`
	StrokeID string  `json:"strokeId,omitempty"`
	Color    string  `json:"color,omitempty"`
	Width    float64 `json:"width,omitempty"`
	Points   []Point `json:"points,omitempty"`
	Done     bool    `json:"done,omitempty"`
}

// Phase values.
const (
	PhaseLobby    = "lobby"
	PhasePlaying  = "playing"
	PhaseRoundEnd = "round_end"
)

// Role values.
const (
	RoleArtist  = "artist"
	RoleGuesser = "guesser"
)

type JoinedMessage struct {
	Type     string `json:"type"`
	PlayerID string `json:"playerId"`
	Token    string `json:"token"`
	RoomCode string `json:"roomCode"`
}

type StateMessage struct {
	Type  string `json:"type"`
	State State  `json:"state"`
}

type PlayerView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Score     int    `json:"score"`
	Connected bool   `json:"connected"`
	IsYou     bool   `json:"isYou,omitempty"`
}

type RoundView struct {
	Number     int    `json:"number"`
	TimeLeftMs int64  `json:"timeLeftMs"`
	Word       string `json:"word,omitempty"`
	Result     string `json:"result,omitempty"` // "win" or "loss" during round_end
	WinnerID   string `json:"winnerId,omitempty"`
	WinnerName string `json:"winnerName,omitempty"`
	Revealed   bool   `json:"revealed,omitempty"`
}

type StrokeView struct {
	ID       string  `json:"id"`
	ArtistID string  `json:"artistId"`
	Color    string  `json:"color"`
	Width    float64 `json:"width"`
	Points   []Point `json:"points"`
	Done     bool    `json:"done"`
	Order    int64   `json:"order"`
}

// HistoryPoint is the points a player earned in a completed round.
type HistoryPoint struct {
	Name   string `json:"name"`
	Points int    `json:"points"`
}

// HistoryEntry is a completed round as shown to clients. Only completed rounds
// are included, so the active round's word is never present here.
type HistoryEntry struct {
	Round      int            `json:"round"`
	Word       string         `json:"word"`
	Result     string         `json:"result"`
	WinnerID   string         `json:"winnerId,omitempty"`
	WinnerName string         `json:"winnerName,omitempty"`
	Artists    []string       `json:"artists,omitempty"`
	Guessers   []string       `json:"guessers,omitempty"`
	Points     []HistoryPoint `json:"points,omitempty"`
	EndedAt    time.Time      `json:"endedAt"`
}

type State struct {
	RoomCode string         `json:"roomCode"`
	Phase    string         `json:"phase"`
	You      string         `json:"you"`
	Players  []PlayerView   `json:"players"`
	Round    RoundView      `json:"round"`
	Strokes  []StrokeView   `json:"strokes"`
	History  []HistoryEntry `json:"history"`
	Rev      int64          `json:"rev"`
	CanStart bool           `json:"canStart,omitempty"`
}

// StrokeEvent message: carries an ordered incremental chunk of a stroke.
type StrokeEvent struct {
	Type     string  `json:"type"`
	Rev      int64   `json:"rev"`
	Round    int     `json:"round"`
	ID       string  `json:"id"`
	ArtistID string  `json:"artistId"`
	Offset   int     `json:"offset"`
	Color    string  `json:"color"`
	Width    float64 `json:"width"`
	Points   []Point `json:"points"`
	Done     bool    `json:"done"`
}

type ChatMessage struct {
	Type     string `json:"type"`
	Kind     string `json:"kind"` // "guess" or "system"
	PlayerID string `json:"playerId,omitempty"`
	Name     string `json:"name,omitempty"`
	Text     string `json:"text"`
	Correct  bool   `json:"correct,omitempty"`
}

type ErrorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}
