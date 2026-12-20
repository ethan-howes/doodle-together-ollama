# Decisions log (autonomous run)

Assumptions made while the user was away, per the planning notes in `PLAN.md`.

- **WebSocket library**: used `github.com/gorilla/websocket` v1.5.3 (mature,
  stable, already fetched from the module proxy).
- **Minimum players / roles**: 3 players minimum; exactly 2 artists and the rest
  are guessers each round. Artists rotate by advancing a window of 2 through the
  join-order list by 2 each round, which gives everyone both roles over time.
- **Game start**: explicit `start` message allowed from any player in the lobby
  once at least 3 players are connected (no separate host role).
- **Typo tolerance**: guesses are trimmed, lowercased, whitespace-collapsed, and
  matched with optimal-string-alignment edit distance (adjacent transposition
  counts as 1 edit). Distance <= 0 for words under 4 chars, <= 1 for 4-8 chars,
  <= 2 for 9+ chars.
- **Scoring**: correct guesser gets 2 points; each artist gets 1 point on a win.
  No points on timeout loss. Values are constants in `internal/game/scoring.go`.
- **Word list**: small built-in list of drawable English words in
  `internal/game/words.go`; avoids repeating words until the list is exhausted.
- **Intermission**: 5s default between rounds, then the next round starts
  automatically; configurable via `-intermission` (tests use a short value).
- **Timers**: 90s default round timer, configurable via `-round`. The client
  counts down locally from the server's `timeLeftMs`.
- **Reconnect**: server issues an opaque random token stored in `localStorage`
  (single `doodle_session_v1` object). Refresh auto-reconnects with it and
  restores score/role/round/strokes. A stale/unknown token falls back to
  creating a fresh player. An invalid join (bad code/name) clears the stored
  session and stops retrying.
- **New players mid-round**: allowed, join as guessers for the current round and
  receive a normal role assignment from the next round. Disconnected players
  stay in the room (marked offline) so they can reconnect; no lobby kick/timeout.
- **Stroke model**: normalized coordinates (0..1), server-authoritative global
  revision numbers and per-stroke offsets; each stroke ID is scoped to
  `round:player:clientStrokeId`. Server broadcasts incremental point chunks and
  returns a full stroke snapshot on (re)join. Clients ignore events with
  `rev <= lastRev` and deduplicate points by offset, giving idempotent ordering.
- **Concurrent merge**: all room state and broadcasts are serialized through a
  single hub goroutine; concurrent artists' messages can never interleave
  partially or overwrite each other's strokes. Per-client writer goroutines with
  buffered send queues prevent slow clients blocking the hub; overflow drops the
  connection.
- **In-progress strokes on refresh**: not restored (stroke prefixes already
  committed to the server snapshot remain). Acceptable for the basic reconnect
  story; avoids partial-stroke replay complexity.
- **Static frontend**: embedded in the Go binary (`//go:embed static`) and served
  from `/`; no build step. Plain JS/HTML/CSS.
- **Room codes**: 3-12 alphanumeric characters, trimmed and uppercased.
- **Security/hardening**: read limit 64KB, max 12 players/room, guess max 120
  runes, stroke message max 1000 points / 100k points per stroke, color must be
  `#rrggbb`, width and coordinates validated/clamped. The secret word is only
  included in personalized state for artists while playing and for everyone
  after round end; guessers' state/frames never carry it before reveal.
