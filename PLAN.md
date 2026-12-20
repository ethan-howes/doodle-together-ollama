# Implementation Plan

Source spec: `doodle-spec.md`

## Guiding approach

Build the game in vertical slices. Milestone 1 proves the riskiest transport
path with a single artist syncing strokes over WebSocket. Multi-artist
concurrent merge and the guessing layer are added only after that path is
working and tested. Each milestone ends with tests/build passing and a git
commit before moving on.

## Milestones

### M1 — Scaffold + single-artist canvas sync over WebSocket

Goal: one artist draws in the browser and every other connected client in the
same room sees the strokes live.

- [x] Initialize Go module and project layout (`cmd/server`, `internal/...`),
      HTTP server serving a static frontend and a WebSocket endpoint.
- [x] Define the JSON message envelope and initial client/server message types
      (join, room state, stroke, error/ack).
- [x] In-memory room registry keyed by room code; players join with room code
      and display name; broadcast membership changes.
- [x] Single active artist per room for now (temporary stand-in for role
      assignment); server relays stroke begin/points/end events and assigns
      monotonic ordering.
- [x] Minimal HTML5 canvas frontend: join form, freehand mouse/touch drawing,
      live rendering of received strokes, basic player list.
- [x] Integration test: multiple simulated WebSocket clients in one room,
      one artist sends strokes, all other clients receive them intact and in
      order.

Exit criteria: `go test ./...` passes (including the WebSocket integration
test), server builds, and a browser smoke test shows one artist drawing live
for other clients.

### M2 — Round / role / word state machine

Goal: server owns room game state, role rotation, secret word visibility, and
the 90s timer.

- [x] Room state machine: lobby -> round active -> round ended -> next round.
- [x] Enforce and test minimum players (>= 2 artists + 1 guesser); assign
      artists and guessers server-side and rotate roles each round so every
      player gets each role.
- [x] Pick a secret word per round; send it only in artist-scoped payloads.
      Guessers' messages and state snapshots must never contain the word.
- [x] Round timer (90s) started server-side; timeout ends round as a loss and
      broadcasts the revealed word to everyone.
- [x] Unit tests for role/round transitions, rotation fairness, min-player
      gating, and timer expiry.

Exit criteria: unit tests for all transitions pass; manual check confirms
artists see the word and guessers do not.

### M3 — Multi-artist concurrent canvas merge

Goal: multiple artists draw on one shared canvas simultaneously without
overwriting or corrupting each other's strokes.

- [x] Server-authoritative stroke identity and ordering: stroke IDs scoped to
      (round, artist, local stroke seq), server-assigned global ordering or
      causal-safe application.
- [x] Persist round strokes server-side; send a canvas snapshot to late
      joiners and reconnecting clients, then apply incremental strokes
      idempotently.
- [x] Client merge logic that keys strokes by stroke ID and applies point
      deltas without interleaving-corrupting another stroke; rendering order
      deterministic on every client.
- [x] Reject/ignore stale or duplicate strokes (e.g. from old rounds) and
      validate payloads.
- [x] Unit tests for merge/idempotency and ordering.
- [x] Integration/concurrency test: multiple artists draw at the same exact
      time; all clients converge to the same stroke set with no lost or
      corrupted strokes.

Exit criteria: race-enabled tests pass; concurrent multi-artist integration
test proves every client receives every stroke correctly.

### M4 — Guessing layer + round end on correct guess

Goal: guessers submit guesses in chat; a correct guess ends the round for
everyone.

- [x] Guess/chat box UI and WebSocket messages; wrong guesses broadcast as
      chat (and never leak the answer); guesses are only accepted from
      guessers during an active round.
- [x] Guess matcher: trim, case-insensitive, reasonable typo tolerance
      (bounded edit distance / length-aware threshold) — pure function with
      unit tests for exact, case/whitespace, typos, near-misses, and
      false-positive resistance.
- [x] First correct guess ends the round as a win for everyone in the room;
      broadcast round result, revealed word, and round-end event.
- [x] Integration test: clients join, round starts, guesser sends correct
      guess, every client receives round-end/result and subsequent guesses are
      rejected.

Exit criteria: guess-matching unit tests and the correct-guess integration
test pass.

### M5 — Scoring and full multi-round game loop

Goal: scores and role rotation work across multiple rounds.

- [x] Scoring rules: points to the guessing player who got it right and to
      the artists on a successful round; no points on timeout loss.
- [x] Keep cumulative scores per player across rounds; expose in room state
      and player list.
- [x] Round-end -> intermission/next-round transition, role rotation, new
      word, cleared canvas, resynced timer.
- [x] Unit tests for scoring, round reset, and multi-round role/score
      transitions.

Exit criteria: unit tests pass; a full multi-round game works end-to-end.

### M6 — Reconnect story

Goal: refreshing mid-round rejoins the same room/round without losing spot.

- [x] Issue a stable player identity/session token stored client-side and
      used on reconnect.
- [x] On reconnect, restore room, player record, role, score, current round
      state, remaining timer, canvas snapshot, and secret word if artist.
- [x] Handle disconnect cleanup/timeouts without destroying a reconnectable
      player mid-round.
- [x] Tests for simulated disconnect + reconnect mid-round restoring state
      (and for stale tokens / unknown rooms).

Exit criteria: browser refresh mid-round returns the player to the same
round and role; reconnect tests pass.

### M7 — Playable frontend polish

Goal: the HTML5 frontend is actually playable, not just an API.

- [x] Lobby/join flow with room code + display name; shareable room code UI.
- [x] Canvas freehand drawing for mouse and touch, with clear/responsive
      canvas sizing and stroke rendering consistent with other clients.
- [x] Player list with names, roles, and scores; visible round timer.
- [x] Guess/chat box with message history and system/round messages.
- [x] Role-aware UI (artists see word + drawing tools; guessers see canvas +
      guess input); round-win/loss overlays and next-round state.
- [x] Manual playtest checklist in a browser (at least 2 artists + 1 guesser).

Exit criteria: manual playtest completes join -> round -> guess win and
timeout loss -> next round -> reconnect.

### M8 — Hardening and final verification

Goal: close gaps across the spec and prove it with the full suite.

- [x] Review message validation, payload size limits, room/player caps, and
      ensure secret word never leaks to guessers in any message or snapshot.
- [x] Run `go test -race ./...` and full build.
- [x] Confirm all spec requirements are covered, including both required
      integration tests (stroke delivery and correct-guess round end).
- [x] Add short README run instructions.

Exit criteria: all checks green; every milestone complete.

## Open questions / assumptions (to resolve during implementation)

- Word list source: assume a small embedded word list until told otherwise.
- Typo tolerance: assume normalized Levenshtein distance <= 1 for words of
  length >= 4 (<= 0 for shorter), tunable in one place.
- Scoring values: assume configurable constants (e.g. guesser 2 pts, each
  artist 1 pt on win); easy to adjust.
- Round pacing: assume a short server-side intermission timer between rounds
  with automatic next-round start; players remain in the room.
- Reconnect token: assume opaque server-generated token kept in
  `localStorage`; no accounts/auth needed.
- Multiple rooms supported concurrently; no persistence beyond process memory.

## Verification log

- Local: `go test ./...`, `go test -race ./...`, `go vet ./...`,
  `go build ./...`, `node --check internal/server/static/app.js` — all pass.
- `verify` subagent: build, vet, unit/integration tests, and race tests all
  pass (exit code 0).
- `review` subagent: reported potential issues around concurrent stroke
  creation, word leakage, reconnect roles, token ownership, and timer races.
  Each was checked against the code and found to be a false positive: all room
  mutation runs in the single hub goroutine (no stroke race); the word is
  gated by `viewer.Role == artist`; reconnect restores the stored role while
  rounds reassign roles; tokens are random bearer session tokens; timer
  callbacks check both round and phase and `endRound` re-checks phase.
  Added tests for same stroke IDs across artists and role enforcement, and
  hid drawing tools from non-artists. No separate `security-auditor` subagent
  was available, so security checks were covered in the review pass and
  tests.
- All milestones M1-M8: complete.

---

# Feature: Round-history persistence

PRD: `tasks/prd-round-history-persistence.md`

Status: RH1–RH4 complete. `staging` is pushed and verified. The final
`staging` → `main` PR is open and awaiting user review/merge:
https://github.com/ethan-howes/doodle-together-ollama/pull/1

Workflow: `staging` branch off `main`; each milestone on its own branch cut from
`staging`. Note: `gh` CLI and GitHub tokens are unavailable in this environment,
so PRs cannot be opened/merged through GitHub; branch integration into
`staging` is done locally with merge commits (`--no-ff`) and pushed, and this is
logged in `DECISIONS.md`.

### RH1 — Durable history store + e2e scaffold

Goal: a tested, dependency-free on-disk store for completed-round records, plus
the Playwright e2e harness the UI milestone will use.

- [x] `internal/history` package: versioned JSON schema, per-room records,
      atomic temp-file+rename writes, append/cap/prune, tolerant loading of
      missing/corrupt/unreadable files.
- [x] Unit tests for append, caps, save/load round-trip, missing/corrupt files,
      concurrent access.
- [x] Playwright e2e scaffold (`e2e/`, config, helper script) per
      `playwright-e2e-setup` skill.

Exit criteria: `go test ./internal/history` and `go test -race` pass; e2e
scaffold runs.

### RH2 — Server integration and restart restore

Goal: completed rounds are recorded at round end, restored on startup, and
delivered to clients in state.

- [x] `Config.DataFile` and `-data` / `DATA_FILE`; empty disables persistence.
- [x] Hub loads history at startup; `endRound` appends a completed-round record
      (win and loss) exactly once; save errors are logged and non-fatal.
- [x] `State.History` (newest-first, max 20) in personalized state; no active
      word leakage through history.
- [x] Integration tests: record on win/loss, appears in state, survives a
      second server instance pointed at the same file, corrupt file tolerated,
      history absent/empty during lobby/active round as appropriate.

Exit criteria: `go test -race ./...` passes with restart-persistence tests.

### RH3 — History UI, e2e spec, and docs

Goal: players see completed rounds in the browser, and Playwright proves it.

- [x] Sidebar "Round history" card with empty state, newest-first entries
      (round, result, word, winner, artists), updates on round end and join.
- [x] Playwright e2e spec plays a round to a win across 3 browser contexts,
      asserts history panel entry and persistence across reload/restart.
- [x] README + DECISIONS updates; manual browser check via `dev-browser`.

Exit criteria: Playwright spec passes; manual browser check confirms panel.

### RH4 — Final verification and hardening

Goal: prove the whole feature and open the final `staging` → `main` PR.

- [x] `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...`,
      `node --check` on frontend JS, `npx playwright test` all pass.
- [x] `review` subagent pass over the feature diff; security-oriented checks
      (secret-word leakage, file path handling, payload caps) covered.
- [x] Attempt final PR; if `gh` is unavailable, mark blocked for PR creation
      only, log it, and leave `staging` pushed with a ready summary. — opened as
      PR #1 once `gh` was authenticated.

Exit criteria: all checks green; final PR opened, or clearly reported as
tooling-blocked with branch ready.

## Feature verification log

- Local: `go build ./...`, `go vet ./...`, `go test ./...`,
  `go test -race ./...`, `node --check internal/server/static/app.js`, and
  `npx playwright test` (3 specs: smoke, US-003 history panel/reload, US-004
  restart persistence) all pass.
- `verify` subagent: RH1, RH2, RH3, and RH4 all passed build/vet/unit/race/e2e
  (plus a dedicated `go vet ./...` run, exit 0, no output).
- `review` subagent: RH1 flagged temp-file permission/rename and empty-room
  concerns; only the empty-record-room load fix was applied (rename preserves
  mode on POSIX). RH2 flagged active-word leakage/race concerns; both verified
  false positives (history only records completed rounds at `endRound`, single
  hub goroutine, mutex-protected store) and covered by
  `TestHistoryNeverContainsActiveRoundWord`. RH3 found no real issues (history
  rendered via `textContent`; restart waits for process exit). No separate
  `security-auditor` subagent was available, so security checks were covered in
  review and tests.
- `dev-browser` manual check: seeded completed rounds in a data file, joined the
  room in headless Chrome, and confirmed the Round history card renders
  newest-first win/loss entries with word, winner, and artists.
- Final PR: initially blocked by missing `gh`/token; `gh` was installed and
  authenticated afterwards, so PR #1 (`staging` → `main`) was opened at
  https://github.com/ethan-howes/doodle-together-ollama/pull/1 and left open
  for user review (not merged). Branches pushed: `staging`,
  `milestone/round-history-store`, `milestone/round-history-server`,
  `milestone/round-history-ui`, `milestone/round-history-verify`.
