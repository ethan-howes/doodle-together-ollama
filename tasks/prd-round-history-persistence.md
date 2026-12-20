# PRD: Round-History Persistence

## Introduction

Doodle Together currently keeps everything in process memory: when a round ends,
its word, result, winner, and participants disappear as soon as the next round
starts, and everything is lost when the server restarts. Players have no way to
look back at what happened earlier in the session.

This feature adds **durable round history**. Every completed round (win or
timeout loss) is recorded, written to a JSON file on disk, reloaded when the
server starts again, and shown to players in a "Round history" panel. History is
scoped per room code, so rejoining the same room shows the same history even
after a server restart.

## Goals

- Record every completed round with its word, result, winner, artists, guessers,
  points awarded, and completion time.
- Persist completed rounds to disk so they survive a server restart.
- Reload persisted history on startup without failing when the file is missing,
  empty, or corrupt.
- Show recent round history to every player in the room, including players who
  join or reconnect mid-session.
- Never leak an active (unrevealed) word through the history payload.
- Keep the write path bounded, atomic, and non-fatal: a disk error must not stop
  gameplay.

## User Stories

### US-001: Record completed rounds durably

**Description:** As a player, I want each finished round to be saved, so that the
game has a record of what happened even after the round is over.

**Acceptance Criteria:**
- [ ] On every round end (win or timeout loss) exactly one history record is
      appended for the room.
- [ ] The record contains round number, word, result (`win`/`loss`), winner
      name (empty on loss), artist names, guesser names, per-player points
      awarded, and a UTC completion timestamp.
- [ ] No record is written for the active round or for an aborted/restarted
      round.
- [ ] Records are capped per room (oldest pruned) and rooms are capped in the
      file (least-recently-updated pruned).
- [ ] Unit tests cover append, cap/prune, save/load round-trip, missing file,
      corrupt file, and unreadable path.

### US-002: Restore history after restart

**Description:** As a player, I want the room's history to still be there after
the server restarts, so that a crash or redeploy does not erase the game's
record.

**Acceptance Criteria:**
- [ ] The server loads the history file at startup and serves it to clients
      joining the same room code.
- [ ] A missing file starts with empty history and does not fail startup.
- [ ] A corrupt file is ignored (logged), starts with empty history, and the
      file is replaced on the next successful save.
- [ ] History is included in personalized room state for every viewer.
- [ ] Integration tests: play a round, create a second server pointed at the
      same data file, join the same room, and assert the round appears.

### US-003: View round history in the UI

**Description:** As a player, I want a history panel in the game screen, so that
I can see previous rounds, words, and winners at a glance.

**Acceptance Criteria:**
- [ ] A "Round history" card appears in the sidebar.
- [ ] Each entry shows round number, result (win/loss), word, winner (if any),
      and artist names.
- [ ] The newest round appears first; the list shows at most 20 entries.
- [ ] The panel updates when a round ends without a page refresh.
- [ ] An empty state ("No rounds played yet") is shown in the lobby.
- [ ] The panel is populated from state on join/reconnect.
- [ ] Verify in browser using dev-browser skill.

### US-004: End-to-end coverage of history persistence

**Description:** As a developer, I want a Playwright test that plays a round and
checks the history UI, so that the feature is protected against regressions.

**Acceptance Criteria:**
- [ ] Playwright e2e suite runs against a real server started by the test.
- [ ] Test joins three players, plays a round to a win using the artist's
      visible word, and asserts the history panel shows the completed round.
- [ ] Test reloads a player and asserts history is still present.
- [ ] `npx playwright test` passes.

## Functional Requirements

- FR-1: Add a `history` package (or equivalent) with a `Store` that persists
  per-room completed-round records to a single JSON file.
- FR-2: The store writes atomically (temp file + rename) and tolerates
  missing/corrupt/unreadable files without crashing the server.
- FR-3: Each completed round is recorded exactly once, after scoring and before
  the intermission timer starts.
- FR-4: A history record includes: round number, word, result, winner ID/name,
  artist names, guesser names, per-player point awards, and `endedAt`.
- FR-5: History is keyed by normalized room code and survives process restart.
- FR-6: Cap each room at 200 records and the file at 100 rooms; prune oldest
  records / least-recently-updated rooms.
- FR-7: Expose the most recent 20 records per room in `State.History`, newest
  first. History contains only completed rounds, so the active word is never
  exposed through it.
- FR-8: Add a `-data` flag (default `doodle-data.json`, env `DATA_FILE`) for the
  history file path. An empty path disables persistence (memory only).
- FR-9: Log persistence load/save failures; never return a gameplay error
  because history could not be saved.
- FR-10: Add a "Round history" sidebar card with result/word/winner/artists and
  an empty state.
- FR-11: Document the feature and the data-file flag in `README.md`.
- FR-12: Tests must not write to the repository; they use `t.TempDir()`.

## Non-Goals

- Persisting active round state (word in progress, timer, canvas strokes,
  players, tokens, scores) across a restart. After a restart, the room starts in
  the lobby; only completed-round history is restored.
- Rebuilding cumulative scoreboards from history after a restart.
- Accounts, authentication, multi-process coordination, or a database.
- Editing/deleting history from the UI, pagination, or export.
- Persisting guesses/chat messages.

## Design Considerations

- Reuse the existing card/panel styling in `internal/server/static/style.css`.
- Place the history card below the players card; keep the sidebar scrollable on
  small screens.
- Keep the history payload small: 20 entries, names only (no IDs needed by the
  UI except winner/artist IDs if useful).
- History entries are read-only; the UI must not let a player change them.

## Technical Considerations

- The hub serializes all room mutations in one goroutine, so recording a round
  can happen inline at `endRound` without locking room state. Disk writes are
  small; write synchronously so tests and shutdown are deterministic, but treat
  errors as non-fatal.
- Persisted player identity is not stable across restarts (IDs are regenerated),
  so records store display names and point awards, not references to live
  players.
- Store must be safe for concurrent use if called outside the hub; use a mutex.
- JSON schema should be versioned (`{"version":1,"rooms":{...}}`) to allow future
  migration.
- Server tests construct `New(Config{DataFile: ...})`; e2e uses a temp data file
  per run.

## Success Metrics

- After a server restart, joining the same room shows all previously completed
  rounds.
- A completed round appears in every connected client's history panel within
  one state broadcast.
- Corrupt or missing data files never prevent the server from starting.
- `go test ./...`, `go test -race ./...`, `go vet ./...`, and
  `npx playwright test` pass.

## Open Questions (resolved autonomously for this run)

- **Durability scope:** the phrase "round-history persistence" is interpreted as
  durable on-disk history of completed rounds, not full game-state checkpointing.
  Rationale: it is the narrowest reading that makes "persistence" meaningful,
  and full active-state restore would require persisting secrets, timers, and
  canvas state far beyond history.
- **File format:** one JSON file for all rooms, keyed by room code, with a
  version field. Rationale: simple, inspectable, atomic replace, no dependency.
- **Scores after restart:** reset. History records the awards for display, but
  cumulative live scores are not rebuilt because player IDs and membership are
  not persisted.
- **History retention:** 200 rounds/room, 100 rooms, 20 shown in UI. Rationale:
  bounds file size and payload while keeping plenty of visible history.
- **When to record:** at round end, including timeout losses, because "round
  history" should include losses and their revealed words.
