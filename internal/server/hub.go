package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	randv2 "math/rand/v2"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"doodle-together/internal/game"
	"doodle-together/internal/history"
)

const (
	maxPlayersPerRoom = 12
	maxStrokePoints   = 100000
	maxGuessRunes     = 120
	maxStrokeIDLen    = 64
	maxHistoryInState = 20
)

var (
	roomCodeRe = regexp.MustCompile(`^[A-Z0-9]{3,12}$`)
	colorRe    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// Config controls runtime behavior; zero values are replaced by defaults.
type Config struct {
	RoundDuration time.Duration
	Intermission  time.Duration
	Words         []string
	// DataFile is the path to the persisted round-history file. An empty path
	// keeps history in memory only.
	DataFile string
}

func (c Config) withDefaults() Config {
	if c.RoundDuration <= 0 {
		c.RoundDuration = 90 * time.Second
	}
	if c.Intermission <= 0 {
		c.Intermission = 5 * time.Second
	}
	if len(c.Words) == 0 {
		c.Words = game.DefaultWords
	}
	return c
}

type Hub struct {
	cfg     Config
	events  chan func()
	done    chan struct{}
	rooms   map[string]*Room
	history *history.Store
}

type Room struct {
	Code       string
	Players    map[string]*Player
	Tokens     map[string]string
	Order      []string
	Phase      string
	Round      int
	Word       string
	UsedWords  map[string]bool
	Artists    map[string]bool
	EndsAt     time.Time
	Result     string
	WinnerID   string
	WinnerName string
	Strokes    map[string]*Stroke
	StrokeList []*Stroke
	StrokeSeq  int64
	Rev        int64
	Timer      *time.Timer
}

type Player struct {
	ID        string
	Name      string
	Token     string
	Score     int
	Role      string
	Connected bool
	Conn      *Client
}

type Stroke struct {
	ID       string
	ArtistID string
	Color    string
	Width    float64
	Points   []Point
	Done     bool
	Order    int64
}

func newHub(cfg Config, store *history.Store) *Hub {
	h := &Hub{
		cfg:     cfg.withDefaults(),
		events:  make(chan func(), 1024),
		done:    make(chan struct{}),
		rooms:   make(map[string]*Room),
		history: store,
	}
	go h.run()
	return h
}

func (h *Hub) run() {
	for {
		select {
		case fn := <-h.events:
			fn()
		case <-h.done:
			return
		}
	}
}

func (h *Hub) enqueue(fn func()) bool {
	select {
	case h.events <- fn:
		return true
	case <-h.done:
		return false
	}
}

func (h *Hub) close() {
	close(h.done)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing is effectively fatal; fall back to a timestamp so
		// IDs remain distinct within a process.
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func normalizeRoomCode(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func (h *Hub) handleJoin(c *Client, msg Incoming) {
	if c.room != nil {
		h.sendError(c, "already joined a room")
		return
	}
	code := normalizeRoomCode(msg.Room)
	if !roomCodeRe.MatchString(code) {
		h.sendError(c, "room code must be 3-12 letters or digits")
		return
	}
	name := strings.TrimSpace(msg.Name)
	if name == "" || utf8.RuneCountInString(name) > 24 {
		h.sendError(c, "display name must be 1-24 characters")
		return
	}
	if len(msg.Token) > 128 {
		h.sendError(c, "invalid reconnect token")
		return
	}

	room := h.rooms[code]
	if room == nil {
		room = &Room{
			Code:      code,
			Players:   make(map[string]*Player),
			Tokens:    make(map[string]string),
			Phase:     PhaseLobby,
			UsedWords: make(map[string]bool),
			Strokes:   make(map[string]*Stroke),
		}
		h.rooms[code] = room
	}

	// Reconnect path: a valid token restores the existing player record.
	if msg.Token != "" {
		if pid, ok := room.Tokens[msg.Token]; ok {
			if p := room.Players[pid]; p != nil {
				if p.Conn != nil && p.Conn != c {
					old := p.Conn
					p.Conn = nil
					_ = old.conn.Close()
				}
				c.room = room
				c.playerID = p.ID
				p.Conn = c
				p.Connected = true
				h.sendJSON(c, JoinedMessage{Type: "joined", PlayerID: p.ID, Token: p.Token, RoomCode: room.Code})
				h.broadcastState(room)
				return
			}
		}
	}

	if len(room.Order) >= maxPlayersPerRoom {
		h.sendError(c, "room is full")
		return
	}

	p := &Player{
		ID:        randomHex(6),
		Name:      name,
		Token:     randomHex(16),
		Connected: true,
		Conn:      c,
	}
	if room.Phase != PhaseLobby {
		// New players joining mid-round act as guessers until the next round
		// when roles are reassigned.
		p.Role = game.RoleGuesser
	}
	room.Players[p.ID] = p
	room.Tokens[p.Token] = p.ID
	room.Order = append(room.Order, p.ID)
	c.room = room
	c.playerID = p.ID

	h.sendJSON(c, JoinedMessage{Type: "joined", PlayerID: p.ID, Token: p.Token, RoomCode: room.Code})
	h.broadcastState(room)
	h.broadcastChat(room, ChatMessage{Type: "chat", Kind: "system", Text: p.Name + " joined the room"})
}

func (h *Hub) handleMessage(c *Client, msg Incoming) {
	if msg.Type == "join" {
		h.handleJoin(c, msg)
		return
	}
	if c.room == nil {
		h.sendError(c, "join a room first")
		return
	}
	room := c.room
	p := room.Players[c.playerID]
	if p == nil || p.Conn != c {
		// Stale connection replaced by a reconnect.
		return
	}

	switch msg.Type {
	case "start":
		h.handleStart(room, c, p)
	case "stroke":
		h.handleStroke(room, c, p, msg)
	case "guess":
		h.handleGuess(room, c, p, msg)
	default:
		h.sendError(c, "unknown message type")
	}
}

func (h *Hub) connectedCount(room *Room) int {
	n := 0
	for _, id := range room.Order {
		if p := room.Players[id]; p != nil && p.Connected {
			n++
		}
	}
	return n
}

func (h *Hub) handleStart(room *Room, c *Client, p *Player) {
	if room.Phase != PhaseLobby {
		h.sendError(c, "game has already started")
		return
	}
	if h.connectedCount(room) < game.MinPlayers {
		h.sendError(c, "need at least 3 players (2 artists + 1 guesser)")
		return
	}
	h.startRound(room)
}

func (h *Hub) pickWord(room *Room) string {
	candidates := make([]string, 0, len(h.cfg.Words))
	for _, w := range h.cfg.Words {
		if !room.UsedWords[w] {
			candidates = append(candidates, w)
		}
	}
	if len(candidates) == 0 {
		room.UsedWords = make(map[string]bool)
		candidates = h.cfg.Words
	}
	w := candidates[randv2.IntN(len(candidates))]
	room.UsedWords[w] = true
	return w
}

func (h *Hub) startRound(room *Room) {
	if room.Timer != nil {
		room.Timer.Stop()
		room.Timer = nil
	}
	room.Round++
	artists, _, err := game.AssignRoles(room.Order, room.Round)
	if err != nil {
		room.Phase = PhaseLobby
		h.broadcastState(room)
		return
	}
	room.Artists = make(map[string]bool, len(artists))
	for _, id := range artists {
		room.Artists[id] = true
	}
	for _, id := range room.Order {
		p := room.Players[id]
		if p == nil {
			continue
		}
		if room.Artists[id] {
			p.Role = game.RoleArtist
		} else {
			p.Role = game.RoleGuesser
		}
	}
	room.Word = h.pickWord(room)
	room.Phase = PhasePlaying
	room.Result = ""
	room.WinnerID = ""
	room.WinnerName = ""
	room.Strokes = make(map[string]*Stroke)
	room.StrokeList = nil
	room.StrokeSeq = 0
	room.EndsAt = time.Now().Add(h.cfg.RoundDuration)

	round := room.Round
	room.Timer = time.AfterFunc(h.cfg.RoundDuration, func() {
		h.enqueue(func() {
			if room.Phase == PhasePlaying && room.Round == round {
				h.endRound(room, false, "")
			}
		})
	})

	h.broadcastState(room)
	h.broadcastChat(room, ChatMessage{
		Type: "chat",
		Kind: "system",
		Text: fmt.Sprintf("Round %d started! Artists, check your word. Guessers, start guessing.", round),
	})
}

func (h *Hub) endRound(room *Room, win bool, guesserID string) {
	if room.Phase != PhasePlaying {
		return
	}
	if room.Timer != nil {
		room.Timer.Stop()
		room.Timer = nil
	}
	room.Phase = PhaseRoundEnd
	var delta map[string]int
	if win {
		room.Result = history.ResultWin
		room.WinnerID = guesserID
		if gp := room.Players[guesserID]; gp != nil {
			room.WinnerName = gp.Name
		}
		artistIDs := make([]string, 0, len(room.Artists))
		for _, id := range room.Order {
			if room.Artists[id] {
				artistIDs = append(artistIDs, id)
			}
		}
		delta = game.ScoreDelta(true, guesserID, artistIDs)
		for id, pts := range delta {
			if p := room.Players[id]; p != nil {
				p.Score += pts
			}
		}
	} else {
		room.Result = history.ResultLoss
		room.WinnerID = ""
		room.WinnerName = ""
	}
	h.recordRound(room, delta)

	if win {
		h.broadcastChat(room, ChatMessage{
			Type: "chat",
			Kind: "system",
			Text: fmt.Sprintf("%s guessed it! The word was %q.", room.WinnerName, room.Word),
		})
	} else {
		h.broadcastChat(room, ChatMessage{
			Type: "chat",
			Kind: "system",
			Text: fmt.Sprintf("Time's up! The word was %q.", room.Word),
		})
	}
	h.broadcastState(room)

	round := room.Round
	room.Timer = time.AfterFunc(h.cfg.Intermission, func() {
		h.enqueue(func() {
			if room.Phase != PhaseRoundEnd || room.Round != round {
				return
			}
			if len(room.Order) < game.MinPlayers {
				room.Phase = PhaseLobby
				room.Timer = nil
				h.broadcastState(room)
				return
			}
			h.startRound(room)
		})
	})
}

// recordRound appends a completed round to durable history. Persistence errors
// are logged and ignored so a disk problem never blocks gameplay.
func (h *Hub) recordRound(room *Room, delta map[string]int) {
	rec := history.Record{
		Round:      room.Round,
		Word:       room.Word,
		Result:     room.Result,
		WinnerID:   room.WinnerID,
		WinnerName: room.WinnerName,
		EndedAt:    time.Now().UTC(),
	}
	for _, id := range room.Order {
		p := room.Players[id]
		if p == nil {
			continue
		}
		if room.Artists[id] {
			rec.Artists = append(rec.Artists, p.Name)
		} else {
			rec.Guessers = append(rec.Guessers, p.Name)
		}
	}
	for _, id := range room.Order {
		p := room.Players[id]
		if p == nil {
			continue
		}
		if pts := delta[id]; pts > 0 {
			rec.Points = append(rec.Points, history.PointAward{Name: p.Name, Points: pts})
		}
	}
	if err := h.history.Append(room.Code, rec); err != nil {
		log.Printf("history: save room %s round %d: %v", room.Code, room.Round, err)
	}
}

// historyFor maps the newest persisted completed rounds for a room into the
// client-facing state payload.
func (h *Hub) historyFor(roomCode string) []HistoryEntry {
	recs := h.history.Records(roomCode, maxHistoryInState)
	out := make([]HistoryEntry, 0, len(recs))
	for _, rec := range recs {
		entry := HistoryEntry{
			Round:      rec.Round,
			Word:       rec.Word,
			Result:     rec.Result,
			WinnerID:   rec.WinnerID,
			WinnerName: rec.WinnerName,
			EndedAt:    rec.EndedAt,
		}
		if len(rec.Artists) > 0 {
			entry.Artists = append([]string(nil), rec.Artists...)
		}
		if len(rec.Guessers) > 0 {
			entry.Guessers = append([]string(nil), rec.Guessers...)
		}
		for _, pt := range rec.Points {
			entry.Points = append(entry.Points, HistoryPoint{Name: pt.Name, Points: pt.Points})
		}
		out = append(out, entry)
	}
	return out
}

func (h *Hub) handleGuess(room *Room, c *Client, p *Player, msg Incoming) {
	if room.Phase != PhasePlaying {
		h.sendError(c, "there is no active round")
		return
	}
	if p.Role != game.RoleGuesser {
		h.sendError(c, "only guessers can submit guesses")
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		h.sendError(c, "guess cannot be empty")
		return
	}
	if utf8.RuneCountInString(text) > maxGuessRunes {
		h.sendError(c, "guess is too long")
		return
	}
	correct := game.GuessMatches(text, room.Word)
	h.broadcastChat(room, ChatMessage{
		Type:     "chat",
		Kind:     "guess",
		PlayerID: p.ID,
		Name:     p.Name,
		Text:     text,
		Correct:  correct,
	})
	if correct {
		h.endRound(room, true, p.ID)
	}
}

func (h *Hub) validPoint(pt Point) (Point, bool) {
	if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsInf(pt.X, 0) || math.IsInf(pt.Y, 0) {
		return Point{}, false
	}
	if pt.X < 0 {
		pt.X = 0
	} else if pt.X > 1 {
		pt.X = 1
	}
	if pt.Y < 0 {
		pt.Y = 0
	} else if pt.Y > 1 {
		pt.Y = 1
	}
	return pt, true
}

func (h *Hub) handleStroke(room *Room, c *Client, p *Player, msg Incoming) {
	if room.Phase != PhasePlaying {
		h.sendError(c, "there is no active round")
		return
	}
	if p.Role != game.RoleArtist {
		h.sendError(c, "only artists can draw")
		return
	}
	if msg.StrokeID == "" || len(msg.StrokeID) > maxStrokeIDLen {
		h.sendError(c, "invalid stroke id")
		return
	}
	if !colorRe.MatchString(msg.Color) {
		h.sendError(c, "invalid stroke color")
		return
	}
	if msg.Width <= 0 || msg.Width > 0.25 || math.IsNaN(msg.Width) || math.IsInf(msg.Width, 0) {
		h.sendError(c, "invalid stroke width")
		return
	}
	if len(msg.Points) == 0 || len(msg.Points) > 1000 {
		h.sendError(c, "stroke message must contain 1-1000 points")
		return
	}
	pts := make([]Point, 0, len(msg.Points))
	for _, raw := range msg.Points {
		pt, ok := h.validPoint(raw)
		if !ok {
			h.sendError(c, "invalid point coordinates")
			return
		}
		pts = append(pts, pt)
	}

	key := fmt.Sprintf("%d:%s:%s", room.Round, p.ID, msg.StrokeID)
	s := room.Strokes[key]
	if s == nil {
		if msg.Done && len(pts) == 0 {
			return
		}
		room.StrokeSeq++
		s = &Stroke{
			ID:       key,
			ArtistID: p.ID,
			Color:    msg.Color,
			Width:    msg.Width,
			Order:    room.StrokeSeq,
		}
		room.Strokes[key] = s
		room.StrokeList = append(room.StrokeList, s)
	} else if s.Done {
		// Ignore extra points sent after a stroke was closed.
		return
	}
	if len(s.Points)+len(pts) > maxStrokePoints {
		h.sendError(c, "stroke is too long")
		return
	}
	offset := len(s.Points)
	s.Points = append(s.Points, pts...)
	if msg.Done {
		s.Done = true
	}
	room.Rev++
	ev := StrokeEvent{
		Type:     "stroke",
		Rev:      room.Rev,
		Round:    room.Round,
		ID:       s.ID,
		ArtistID: s.ArtistID,
		Offset:   offset,
		Color:    s.Color,
		Width:    s.Width,
		Points:   append([]Point(nil), pts...),
		Done:     s.Done,
	}
	h.broadcastJSON(room, ev)
}

func (h *Hub) disconnect(c *Client) {
	room := c.room
	if room == nil {
		return
	}
	p := room.Players[c.playerID]
	if p == nil || p.Conn != c {
		return
	}
	p.Conn = nil
	p.Connected = false
	h.broadcastState(room)
}

func (h *Hub) buildState(room *Room, viewer *Player) State {
	st := State{
		RoomCode: room.Code,
		Phase:    room.Phase,
		You:      viewer.ID,
		Players:  make([]PlayerView, 0, len(room.Order)),
		Rev:      room.Rev,
	}
	for _, id := range room.Order {
		p := room.Players[id]
		if p == nil {
			continue
		}
		st.Players = append(st.Players, PlayerView{
			ID:        p.ID,
			Name:      p.Name,
			Role:      p.Role,
			Score:     p.Score,
			Connected: p.Connected,
			IsYou:     p.ID == viewer.ID,
		})
	}
	rv := RoundView{Number: room.Round}
	if room.Phase == PhasePlaying {
		left := time.Until(room.EndsAt)
		if left < 0 {
			left = 0
		}
		rv.TimeLeftMs = left.Milliseconds()
		if viewer.Role == game.RoleArtist {
			rv.Word = room.Word
		}
	} else if room.Phase == PhaseRoundEnd {
		rv.Word = room.Word
		rv.Revealed = true
		rv.Result = room.Result
		rv.WinnerID = room.WinnerID
		rv.WinnerName = room.WinnerName
	}
	st.Round = rv
	if room.Phase == PhasePlaying || room.Phase == PhaseRoundEnd {
		st.Strokes = make([]StrokeView, 0, len(room.StrokeList))
		for _, s := range room.StrokeList {
			st.Strokes = append(st.Strokes, StrokeView{
				ID:       s.ID,
				ArtistID: s.ArtistID,
				Color:    s.Color,
				Width:    s.Width,
				Points:   append([]Point(nil), s.Points...),
				Done:     s.Done,
				Order:    s.Order,
			})
		}
	}
	if room.Phase == PhaseLobby && h.connectedCount(room) >= game.MinPlayers {
		st.CanStart = true
	}
	st.History = h.historyFor(room.Code)
	return st
}

func (h *Hub) broadcastState(room *Room) {
	for _, id := range room.Order {
		p := room.Players[id]
		if p == nil || p.Conn == nil {
			continue
		}
		st := h.buildState(room, p)
		h.sendJSON(p.Conn, StateMessage{Type: "state", State: st})
	}
}

func (h *Hub) broadcastChat(room *Room, msg ChatMessage) {
	h.broadcastJSON(room, msg)
}

func (h *Hub) broadcastJSON(room *Room, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	for _, id := range room.Order {
		p := room.Players[id]
		if p == nil || p.Conn == nil {
			continue
		}
		p.Conn.enqueue(data)
	}
}

func (h *Hub) sendJSON(c *Client, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.enqueue(data)
}

func (h *Hub) sendError(c *Client, message string) {
	h.sendJSON(c, ErrorMessage{Type: "error", Message: message})
}
