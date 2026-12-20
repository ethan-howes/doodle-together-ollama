# Doodle Together

A real-time multiplayer drawing and guessing game written in Go with a plain
HTML5 canvas frontend (no build step).

## Run

```sh
go run ./cmd/server
# open http://localhost:8080
```

Flags / environment:

- `-addr` (default `:8080`, or `ADDR`)
- `-round` (default `90s`)
- `-intermission` (default `5s`)
- `-data` (default `doodle-data.json`, or `DATA_FILE`): JSON file where
  completed-round history is persisted. Set it to an empty string to keep
  history in memory only.

Open the page in at least 3 browser tabs/devices, join the same room code with
different names, and click **Start game**.

## How to play

- Each round the server picks **2 artists** and everyone else is a **guesser**.
  Roles rotate every round.
- Artists see the secret word and share one canvas. Draw with mouse or touch.
  Strokes are merged live across all clients without overwriting each other.
- Guessers see the canvas update live and type guesses in the chat box. A
  correct guess (trimmed, case-insensitive, small typos tolerated) ends the
  round with a win for everyone.
- A 90s timer ends the round as a loss if nobody guesses correctly; the word is
  revealed at round end.
- Scoring: correct guesser +2, each artist +1 on a win. No points on timeout.
- Refreshing mid-round automatically reconnects using a local session token and
  restores your room, role, score, word (if artist), and canvas.
- After the intermission timer, the next round starts automatically.
- Every completed round (win or timeout loss) is recorded in a per-room **Round
  history** panel in the sidebar, newest first, showing the word, result,
  winner, artists, and points awarded. History is saved to the `-data` file and
  reappears when joining the same room code after a server restart. Active
  round state, live scores, and the canvas reset on restart; history never
  contains the current round's unrevealed word.

## Tests

```sh
go test ./...
go test -race ./...
```

- `internal/history`: unit tests for the durable JSON round-history store
  (append/upsert, record/room caps, atomic save/load, missing/corrupt/unreadable
  files, concurrent access).
- `internal/game`: unit tests for guess matching, scoring, and role rotation.
- `internal/server`: WebSocket integration tests for single-artist broadcast,
  concurrent multi-artist merging, grouped stroke chunks/snapshots, correct
  guess ending the round for everyone, timeout reveal, reconnect, and
  multi-round rotation/scoring, plus round-history recording, word privacy, and
  restore across a fresh server instance.

### Browser end-to-end tests

```sh
npm install
npx playwright install chromium   # first time only
npm run test:e2e                  # or: npx playwright test
```

Playwright specs in `e2e/` launch the Go server on a random port with a
throwaway history file, drive three browser contexts through a round, and verify
the round-history panel, reload reconnect, and persistence across a server
restart.
