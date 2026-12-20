package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type testPlayer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Score     int    `json:"score"`
	Connected bool   `json:"connected"`
	IsYou     bool   `json:"isYou"`
}

type testRound struct {
	Number     int    `json:"number"`
	TimeLeftMs int64  `json:"timeLeftMs"`
	Word       string `json:"word"`
	Result     string `json:"result"`
	WinnerID   string `json:"winnerId"`
	WinnerName string `json:"winnerName"`
	Revealed   bool   `json:"revealed"`
}

type testStroke struct {
	ID       string  `json:"id"`
	ArtistID string  `json:"artistId"`
	Color    string  `json:"color"`
	Width    float64 `json:"width"`
	Points   []Point `json:"points"`
	Done     bool    `json:"done"`
	Order    int64   `json:"order"`
}

type testState struct {
	RoomCode string       `json:"roomCode"`
	Phase    string       `json:"phase"`
	You      string       `json:"you"`
	Players  []testPlayer `json:"players"`
	Round    testRound    `json:"round"`
	Strokes  []testStroke `json:"strokes"`
	Rev      int64        `json:"rev"`
	CanStart bool         `json:"canStart"`
}

type serverMsg struct {
	Type string `json:"type"`

	State testState `json:"state"`

	// joined
	PlayerID string `json:"playerId"`
	Token    string `json:"token"`
	RoomCode string `json:"roomCode"`

	// stroke
	Rev      int64   `json:"rev"`
	Round    int     `json:"round"`
	ID       string  `json:"id"`
	ArtistID string  `json:"artistId"`
	Offset   int     `json:"offset"`
	Color    string  `json:"color"`
	Width    float64 `json:"width"`
	Points   []Point `json:"points"`
	Done     bool    `json:"done"`

	// chat
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
	Message string `json:"message"`
}

type testClient struct {
	t      *testing.T
	name   string
	conn   *websocket.Conn
	msgs   chan serverMsg
	closed chan struct{}
	once   sync.Once
}

func newTestServer(t *testing.T, cfg Config) string {
	t.Helper()
	if cfg.Intermission == 0 {
		cfg.Intermission = time.Duration(5) * time.Second
	}
	srv := New(cfg)
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
}

func dialClient(t *testing.T, url, name string) *testClient {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", name, err)
	}
	tc := &testClient{
		t:      t,
		name:   name,
		conn:   conn,
		msgs:   make(chan serverMsg, 512),
		closed: make(chan struct{}),
	}
	t.Cleanup(tc.close)
	go func() {
		defer close(tc.closed)
		// Do not close msgs while wait() may read; wait() selects on closed too.
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var m serverMsg
			if err := json.Unmarshal(data, &m); err != nil {
				continue
			}
			tc.msgs <- m
		}
	}()
	return tc
}

func (c *testClient) close() {
	c.once.Do(func() {
		_ = c.conn.Close()
	})
}

func (c *testClient) send(v any) {
	c.t.Helper()
	if err := c.conn.WriteJSON(v); err != nil {
		c.t.Fatalf("%s write: %v", c.name, err)
	}
}

func (c *testClient) wait(pred func(serverMsg) bool, desc string) serverMsg {
	c.t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case m := <-c.msgs:
			if pred(m) {
				return m
			}
		case <-c.closed:
			c.t.Fatalf("%s: connection closed while waiting for %s", c.name, desc)
		case <-timer.C:
			c.t.Fatalf("%s: timeout waiting for %s", c.name, desc)
		}
	}
}

func (c *testClient) waitState(desc string, pred func(testState) bool) serverMsg {
	c.t.Helper()
	return c.wait(func(m serverMsg) bool {
		return m.Type == "state" && pred(m.State)
	}, desc)
}

func (c *testClient) join(room, name, token string) serverMsg {
	c.t.Helper()
	c.send(map[string]any{"type": "join", "room": room, "name": name, "token": token})
	return c.wait(func(m serverMsg) bool { return m.Type == "joined" }, "joined")
}

func findPlayer(st testState, id string) testPlayer {
	for _, p := range st.Players {
		if p.ID == id {
			return p
		}
	}
	return testPlayer{}
}

func findMe(st testState) testPlayer {
	for _, p := range st.Players {
		if p.IsYou {
			return p
		}
	}
	return testPlayer{}
}

func joinThree(t *testing.T, url string) ([]*testClient, []serverMsg) {
	t.Helper()
	clients := []*testClient{
		dialClient(t, url, "alice"),
		dialClient(t, url, "bob"),
		dialClient(t, url, "carol"),
	}
	names := []string{"alice", "bob", "carol"}
	joined := make([]serverMsg, 3)
	for i, c := range clients {
		joined[i] = c.join("ROOM1", names[i], "")
	}
	for _, c := range clients {
		c.waitState("lobby state", func(st testState) bool {
			return st.Phase == PhaseLobby && len(st.Players) == 3
		})
	}
	return clients, joined
}

func startGame(t *testing.T, clients []*testClient) {
	t.Helper()
	clients[0].send(map[string]any{"type": "start"})
}

func TestSingleArtistStrokeBroadcast(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Words: []string{"pizza"}})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	var artist *testClient
	var artistID string
	var artistState, guesserState testState
	for i, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		if st.Round.Word != "" {
			if artist == nil {
				artist = c
				artistID = joined[i].PlayerID
				artistState = st
			}
		} else {
			guesserState = st
		}
	}
	if artist == nil {
		t.Fatal("no artist received the secret word")
	}
	if artistState.Round.Word != "pizza" {
		t.Fatalf("artist word = %q, want pizza", artistState.Round.Word)
	}
	if guesserState.Round.Word != "" {
		t.Fatalf("guesser state leaked word: %q", guesserState.Round.Word)
	}
	if guesserState.Round.Revealed {
		t.Fatal("word should not be marked revealed during play")
	}

	stroke := map[string]any{
		"type":     "stroke",
		"strokeId": "s1",
		"color":    "#ff0000",
		"width":    0.01,
		"points":   []map[string]float64{{"x": 0.1, "y": 0.2}, {"x": 0.3, "y": 0.4}},
		"done":     true,
	}
	artist.send(stroke)

	for _, c := range clients {
		m := c.wait(func(m serverMsg) bool { return m.Type == "stroke" }, "stroke broadcast")
		if m.ID != "1:"+artistID+":s1" {
			t.Errorf("%s: stroke id = %q, want %q", c.name, m.ID, "1:"+artistID+":s1")
		}
		if m.ArtistID != artistID {
			t.Errorf("%s: artistId = %q, want %q", c.name, m.ArtistID, artistID)
		}
		if m.Offset != 0 || !m.Done || m.Color != "#ff0000" || m.Width != 0.01 {
			t.Errorf("%s: unexpected stroke event: %+v", c.name, m)
		}
		if len(m.Points) != 2 || m.Points[0].X != 0.1 || m.Points[1].Y != 0.4 {
			t.Errorf("%s: points = %+v", c.name, m.Points)
		}
		if m.Rev <= 0 {
			t.Errorf("%s: rev = %d, want > 0", c.name, m.Rev)
		}
	}
}

func TestConcurrentMultiArtistMerge(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Words: []string{"pizza"}})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	var artists []*testClient
	var artistIDs []string
	for i, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		if st.Round.Word != "" {
			artists = append(artists, c)
			artistIDs = append(artistIDs, joined[i].PlayerID)
		}
	}
	if len(artists) != 2 {
		t.Fatalf("got %d artists, want 2", len(artists))
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range artists {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			for j := 0; j < 4; j++ {
				_ = artists[i].conn.WriteJSON(map[string]any{
					"type":     "stroke",
					"strokeId": string(rune('a'+j)) + string(rune('0'+i)),
					"color":    "#112233",
					"width":    0.01,
					"points": []map[string]float64{
						{"x": float64(j) / 10, "y": float64(i) / 10},
						{"x": float64(j)/10 + 0.02, "y": float64(i)/10 + 0.02},
					},
					"done": true,
				})
			}
		}(i)
	}
	close(start)
	wg.Wait()

	want := make(map[string][]Point)
	for i := range artists {
		for j := 0; j < 4; j++ {
			local := string(rune('a'+j)) + string(rune('0'+i))
			id := "1:" + artistIDs[i] + ":" + local
			want[id] = []Point{
				{X: float64(j) / 10, Y: float64(i) / 10},
				{X: float64(j)/10 + 0.02, Y: float64(i)/10 + 0.02},
			}
		}
	}

	for _, c := range clients {
		got := make(map[string]serverMsg)
		lastRev := int64(0)
		for len(got) < len(want) {
			m := c.wait(func(m serverMsg) bool { return m.Type == "stroke" }, "all concurrent strokes")
			if m.Rev <= lastRev {
				t.Errorf("%s: non-increasing rev %d after %d", c.name, m.Rev, lastRev)
			}
			lastRev = m.Rev
			if _, dup := got[m.ID]; dup {
				t.Errorf("%s: duplicate stroke id %s", c.name, m.ID)
			}
			got[m.ID] = m
		}
		if len(got) != len(want) {
			t.Fatalf("%s: got %d strokes, want %d", c.name, len(got), len(want))
		}
		for id, pts := range want {
			m, ok := got[id]
			if !ok {
				t.Errorf("%s: missing stroke %s", c.name, id)
				continue
			}
			if len(m.Points) != len(pts) || m.Points[0] != pts[0] || m.Points[1] != pts[1] {
				t.Errorf("%s: stroke %s points = %+v, want %+v", c.name, id, m.Points, pts)
			}
			if !m.Done || m.Offset != 0 {
				t.Errorf("%s: stroke %s offset/done = %d/%v", c.name, id, m.Offset, m.Done)
			}
		}
	}
}

func TestGroupedStrokeChunksReconnectSnapshot(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Words: []string{"pizza"}})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	var artist *testClient
	var artistID string
	for i, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		if st.Round.Word != "" {
			artist = c
			artistID = joined[i].PlayerID
			break
		}
	}
	if artist == nil {
		t.Fatal("no artist")
	}
	artist.send(map[string]any{
		"type": "stroke", "strokeId": "chunked", "color": "#0000ff", "width": 0.02,
		"points": []map[string]float64{{"x": 0.1, "y": 0.1}}, "done": false,
	})
	first := artist.wait(func(m serverMsg) bool { return m.Type == "stroke" }, "first chunk")
	if first.Offset != 0 || first.Done {
		t.Fatalf("first chunk offset=%d done=%v", first.Offset, first.Done)
	}
	artist.send(map[string]any{
		"type": "stroke", "strokeId": "chunked", "color": "#0000ff", "width": 0.02,
		"points": []map[string]float64{{"x": 0.2, "y": 0.2}, {"x": 0.3, "y": 0.3}}, "done": true,
	})
	second := artist.wait(func(m serverMsg) bool { return m.Type == "stroke" }, "second chunk")
	if second.Offset != 1 || !second.Done || len(second.Points) != 2 {
		t.Fatalf("second chunk = %+v", second)
	}
	if second.ID != "1:"+artistID+":chunked" || second.Rev <= first.Rev {
		t.Fatalf("second chunk id/rev = %s/%d", second.ID, second.Rev)
	}

	// Late join / reconnect snapshot includes the full stroke.
	late := dialClient(t, url, "late")
	joinedLate := late.join("ROOM1", "late", "")
	st := late.waitState("snapshot", func(st testState) bool {
		return st.Phase == PhasePlaying && len(st.Strokes) == 1
	}).State
	if joinedLate.PlayerID == "" {
		t.Fatal("expected player id for late joiner")
	}
	if len(st.Strokes[0].Points) != 3 || st.Strokes[0].Points[2].X != 0.3 || !st.Strokes[0].Done {
		t.Fatalf("snapshot stroke = %+v", st.Strokes[0])
	}
	if st.Round.Word != "" {
		t.Fatal("new mid-round player should be a guesser and not see the word")
	}
}

func TestCorrectGuessEndsRoundForEveryone(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Intermission: 2 * time.Second, Words: []string{"pizza"}})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	var guesser *testClient
	var guesserID string
	var artistIDs []string
	for i, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		if st.Round.Word == "" {
			guesser = c
			guesserID = joined[i].PlayerID
		} else {
			artistIDs = append(artistIDs, joined[i].PlayerID)
		}
	}
	if guesser == nil {
		t.Fatal("no guesser found")
	}

	guesser.send(map[string]any{"type": "guess", "text": "burger"})
	for _, c := range clients {
		m := c.wait(func(m serverMsg) bool {
			return m.Type == "chat" && m.Kind == "guess"
		}, "wrong guess chat")
		if m.Correct || m.Text != "burger" {
			t.Errorf("%s: wrong guess chat = %+v", c.name, m)
		}
	}

	guesser.send(map[string]any{"type": "guess", "text": "  PIZZA  "})
	for _, c := range clients {
		correct := c.wait(func(m serverMsg) bool {
			return m.Type == "chat" && m.Kind == "guess" && m.Correct
		}, "correct guess chat")
		if correct.Name != "alice" && correct.PlayerID != guesserID {
			// Name is checked loosely; the ID is authoritative.
			t.Errorf("%s: wrong guesser in chat: %+v", c.name, correct)
		}
		end := c.waitState("round end win", func(st testState) bool {
			return st.Phase == PhaseRoundEnd
		}).State
		if end.Round.Result != "win" {
			t.Errorf("%s: result = %q, want win", c.name, end.Round.Result)
		}
		if end.Round.Word != "pizza" || !end.Round.Revealed {
			t.Errorf("%s: word not revealed at round end: %+v", c.name, end.Round)
		}
		if end.Round.WinnerID != guesserID {
			t.Errorf("%s: winnerId = %q, want %q", c.name, end.Round.WinnerID, guesserID)
		}
		for _, p := range end.Players {
			if p.ID == guesserID {
				if p.Score != 2 {
					t.Errorf("%s: guesser score = %d, want 2", c.name, p.Score)
				}
			} else if p.Score != 1 {
				t.Errorf("%s: artist score = %d, want 1", c.name, p.Score)
			}
		}
	}

	// Guesses after round end are rejected.
	guesser.send(map[string]any{"type": "guess", "text": "pizza"})
	errMsg := guesser.wait(func(m serverMsg) bool { return m.Type == "error" }, "rejected late guess")
	if errMsg.Message == "" {
		t.Error("expected error message for guess after round end")
	}
}

func TestTimeoutEndsRoundAsLossAndRevealsWord(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 150 * time.Millisecond, Intermission: 5 * time.Second, Words: []string{"pizza"}})
	clients, _ := joinThree(t, url)
	startGame(t, clients)

	for _, c := range clients {
		end := c.waitState("timeout round end", func(st testState) bool {
			return st.Phase == PhaseRoundEnd
		}).State
		if end.Round.Result != "loss" {
			t.Errorf("%s: result = %q, want loss", c.name, end.Round.Result)
		}
		if end.Round.Word != "pizza" || !end.Round.Revealed {
			t.Errorf("%s: revealed word = %q revealed=%v", c.name, end.Round.Word, end.Round.Revealed)
		}
		for _, p := range end.Players {
			if p.Score != 0 {
				t.Errorf("%s: player %s scored %d on loss", c.name, p.Name, p.Score)
			}
		}
	}
}

func TestReconnectMidRoundRestoresState(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Intermission: 5 * time.Second, Words: []string{"pizza"}})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	// Find an artist using alice (index 0) if possible; otherwise pick any.
	artistIdx := -1
	for i, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		if st.Round.Word != "" && artistIdx == -1 {
			artistIdx = i
		}
	}
	if artistIdx == -1 {
		t.Fatal("no artist")
	}
	artist := clients[artistIdx]
	artistID := joined[artistIdx].PlayerID
	token := joined[artistIdx].Token

	artist.send(map[string]any{
		"type": "stroke", "strokeId": "r1", "color": "#ff0000", "width": 0.01,
		"points": []map[string]float64{{"x": 0.5, "y": 0.5}}, "done": true,
	})
	for _, c := range clients {
		c.wait(func(m serverMsg) bool { return m.Type == "stroke" }, "stroke before reconnect")
	}

	artist.close()
	observer := clients[(artistIdx+1)%len(clients)]
	observer.waitState("offline state", func(st testState) bool {
		p := findPlayer(st, artistID)
		return p.ID != "" && !p.Connected
	})

	reconnected := dialClient(t, url, "alice-reconnected")
	j := reconnected.join("ROOM1", "alice", token)
	if j.PlayerID != artistID {
		t.Fatalf("reconnect playerId = %q, want %q", j.PlayerID, artistID)
	}
	if j.Token != token {
		t.Fatalf("reconnect token changed")
	}
	st := reconnected.waitState("restored state", func(st testState) bool {
		return st.Phase == PhasePlaying && st.You == artistID
	}).State
	meP := findMe(st)
	if meP.Role != RoleArtist {
		t.Errorf("restored role = %q, want artist", meP.Role)
	}
	if !meP.Connected {
		t.Error("restored player should be connected")
	}
	if st.Round.Number != 1 || st.Round.Word != "pizza" {
		t.Errorf("restored round = %+v", st.Round)
	}
	if len(st.Strokes) != 1 || st.Strokes[0].ID != "1:"+artistID+":r1" {
		t.Fatalf("restored strokes = %+v", st.Strokes)
	}
	if st.Strokes[0].Points[0] != (Point{X: 0.5, Y: 0.5}) {
		t.Errorf("restored stroke point = %+v", st.Strokes[0].Points)
	}

	// A stale token creates a fresh player rather than hijacking the existing one.
	stale := dialClient(t, url, "stale")
	staleJoined := stale.join("ROOM1", "mallory", "not-a-real-token")
	if staleJoined.PlayerID == artistID {
		t.Fatal("stale token reused an existing player session")
	}
}

func TestSameStrokeIDFromDifferentArtistsDoesNotCollide(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Intermission: 5 * time.Second, Words: []string{"pizza"}})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	var artists []*testClient
	var artistIDs []string
	for i, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		if st.Round.Word != "" {
			artists = append(artists, c)
			artistIDs = append(artistIDs, joined[i].PlayerID)
		}
	}
	if len(artists) != 2 {
		t.Fatalf("got %d artists, want 2", len(artists))
	}
	for i, a := range artists {
		a.send(map[string]any{
			"type": "stroke", "strokeId": "same", "color": "#123456", "width": 0.01,
			"points": []map[string]float64{{"x": 0.25 * float64(i+1), "y": 0.5}}, "done": true,
		})
	}
	for _, c := range clients {
		seen := map[string]bool{}
		for len(seen) < 2 {
			m := c.wait(func(m serverMsg) bool { return m.Type == "stroke" }, "distinct stroke events")
			if seen[m.ID] {
				t.Fatalf("%s: duplicate id %s", c.name, m.ID)
			}
			seen[m.ID] = true
		}
		for i, id := range artistIDs {
			wantID := "1:" + id + ":same"
			if !seen[wantID] {
				t.Errorf("%s: missing %s for artist index %d; got %v", c.name, wantID, i, seen)
			}
		}
	}
}

func TestRoleEnforcementRejectsWrongMessageTypes(t *testing.T) {
	url := newTestServer(t, Config{RoundDuration: 30 * time.Second, Intermission: 5 * time.Second, Words: []string{"pizza"}})
	clients, _ := joinThree(t, url)
	startGame(t, clients)

	var guesser, artist *testClient
	for _, c := range clients {
		st := c.waitState("play state", func(st testState) bool { return st.Phase == PhasePlaying }).State
		meP := findMe(st)
		if meP.Role == RoleGuesser {
			guesser = c
		} else if meP.Role == RoleArtist {
			artist = c
		}
	}
	if guesser == nil || artist == nil {
		t.Fatal("expected one guesser and one artist")
	}

	guesser.send(map[string]any{
		"type": "stroke", "strokeId": "nope", "color": "#000000", "width": 0.01,
		"points": []map[string]float64{{"x": 0.1, "y": 0.1}}, "done": true,
	})
	if m := guesser.wait(func(m serverMsg) bool { return m.Type == "error" }, "guesser draw rejection"); m.Message == "" {
		t.Error("expected non-empty error for guesser drawing")
	}

	artist.send(map[string]any{"type": "guess", "text": "pizza"})
	if m := artist.wait(func(m serverMsg) bool { return m.Type == "error" }, "artist guess rejection"); m.Message == "" {
		t.Error("expected non-empty error for artist guessing")
	}
}

func TestRoleRotationAndScoringAcrossRounds(t *testing.T) {
	url := newTestServer(t, Config{
		RoundDuration: 10 * time.Second,
		Intermission:  60 * time.Millisecond,
		Words:         []string{"pizza", "owl", "rocket"},
	})
	clients, joined := joinThree(t, url)
	startGame(t, clients)

	seenArtist := map[string]bool{}
	seenGuesser := map[string]bool{}
	wantScores := map[string]int{}
	ids := []string{joined[0].PlayerID, joined[1].PlayerID, joined[2].PlayerID}

	for round := 1; round <= 3; round++ {
		var artistWord string
		var artistIDs, guesserIDs []string
		for i, c := range clients {
			st := c.waitState("round playing state", func(st testState) bool {
				return st.Phase == PhasePlaying && st.Round.Number == round
			}).State
			meP := findMe(st)
			if meP.Role == RoleArtist {
				seenArtist[ids[i]] = true
				artistIDs = append(artistIDs, ids[i])
				artistWord = st.Round.Word
			} else if meP.Role == RoleGuesser {
				seenGuesser[ids[i]] = true
				guesserIDs = append(guesserIDs, ids[i])
				if st.Round.Word != "" {
					t.Errorf("round %d: guesser leaked word %q", round, st.Round.Word)
				}
			}
		}
		if len(artistIDs) != 2 || len(guesserIDs) != 1 || artistWord == "" {
			t.Fatalf("round %d: artists=%v guessers=%v word=%q", round, artistIDs, guesserIDs, artistWord)
		}

		// Find the guesser client and submit the correct word.
		var guesserClient *testClient
		for i, c := range clients {
			if ids[i] == guesserIDs[0] {
				guesserClient = c
			}
		}
		guesserClient.send(map[string]any{"type": "guess", "text": artistWord})

		for _, id := range artistIDs {
			wantScores[id]++
		}
		wantScores[guesserIDs[0]] += 2

		for _, c := range clients {
			end := c.waitState("round end state", func(st testState) bool {
				return st.Phase == PhaseRoundEnd && st.Round.Number == round
			}).State
			if end.Round.Result != "win" || end.Round.Word != artistWord {
				t.Errorf("round %d %s: end state round=%+v", round, c.name, end.Round)
			}
			for _, id := range ids {
				p := findPlayer(end, id)
				if p.Score != wantScores[id] {
					t.Errorf("round %d %s: score for %s = %d, want %d", round, c.name, p.Name, p.Score, wantScores[id])
				}
			}
		}
	}
	for _, id := range ids {
		if !seenArtist[id] {
			t.Errorf("player %s never became an artist", id)
		}
		if !seenGuesser[id] {
			t.Errorf("player %s never became a guesser", id)
		}
	}
}
