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

## Round-history persistence feature (autonomous run 2)

- **Interpretation of "round-history persistence"**: durable on-disk record of
  *completed* rounds (word, result, winner, artists, guessers, points, time),
  keyed by room code and reloaded on restart. Active round state (live word,
  timer, strokes, players, tokens) is not persisted across a restart; after a
  restart the room starts in the lobby with its history intact. Rationale: this
  is the narrowest meaningful reading of "history persistence"; full state
  checkpointing would need to persist secrets and timers and was not requested.
- **Storage format**: single versioned JSON file (`doodle-data.json` by
  default; `-data` flag / `DATA_FILE` env; empty string disables persistence and
  keeps history in memory). Per-room record cap 200, file room cap 100, newest
  20 shown via state. Atomic writes via temp file + rename. Corrupt/missing
  files are logged and treated as empty history; load/save errors never block
  gameplay.
- **Cumulative scores across restart**: not persisted/rebuilt. History stores
  the point awards for each completed round for display, but live room scores
  reset when the server restarts because player IDs/membership are not
  persisted.
- **History privacy**: history only ever contains completed rounds, whose words
  were already revealed at round end. The active round's word is never part of
  the history payload, so guessers cannot learn it from history.
- **Where recording happens**: inside the hub's serialized `endRound`, after
  scoring, for both wins and timeout losses. Exactly one record per completed
  round (keyed/deduped by room + round number defensively).
- **New `internal/history` package** for the store so it can be unit-tested
  independently of the WebSocket hub.
- **`gh` CLI unavailable during implementation**: GitHub PR creation/merge
  (`gh pr create`, `gh pr merge`) could not run then (no `gh`, no token).
  Fallback: cut each `milestone/*` branch from `staging`, integrate with
  `git merge --no-ff` into `staging`, push `staging` and milestone branches,
  leaving the final `staging` → `main` PR unopened. Resolved later: `gh` was
  installed and authenticated, and PR #1 was opened (see Final status).
- **Playwright e2e**: added `e2e/` suite at project root (per AGENTS.md) that
  launches the Go server with a temp data file, drives 3 browser contexts, and
  verifies the history panel + persistence across a server restart and reload.
  The fixture mutates a single server handle on `restart()` so cleanup always
  stops the current process; server intermission is set to 30s in e2e so the
  round-end overlay stays visible for assertions.
- **Tooling failures during autonomous run**: `docs` subagent failed twice with
  a context-length error even on a short prompt; README and doc comments were
  updated manually instead. `gh` CLI was unavailable during implementation, so
  branches were pushed and merged into `staging` locally with `--no-ff`; it was
  installed/authenticated afterwards and PR #1 was opened.
- **Review false positives rejected**: RH1 review flagged POSIX temp-file
  permission/rename behavior (rename preserves the temp file's 0644 mode) and
  memory-only mode data loss (explicit opt-in). RH2 review flagged active-word
  leakage and history races (history is only appended in `endRound` after the
  word is revealed, and all hub room access runs in the single hub goroutine;
  store access is mutex-protected). A genuine RH1 improvement was applied: empty
  record lists are ignored on load.
- **`dev-browser` manual check**: required a running current server on a fresh
  port; verified the history panel renders seeded completed rounds newest-first
  with win/loss badges, words, winner, and artists. `dev-browser` and Playwright
  were installed via `npx`/local devDependency since global npm install lacked
  permissions.
- **Final status**: RH1–RH4 complete on `staging` with all checks green. The
  `staging` → `main` PR was initially tooling-blocked (no `gh`/token); after
  `gh` was installed and authenticated, it was opened as PR #1:
  https://github.com/ethan-howes/doodle-together-ollama/pull/1. It is left open
  for the user; `main` was not modified/merged.
