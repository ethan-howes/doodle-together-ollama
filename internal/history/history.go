// Package history stores completed doodle rounds on disk so that room history
// survives a server restart.
//
// The store keeps a versioned JSON document keyed by room code. Writes are
// atomic (temp file + rename) and best-effort: a missing, unreadable, or
// corrupt file never prevents the server from starting, and a failed save never
// stops gameplay. Callers are expected to log load/save errors and continue.
package history

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// SchemaVersion is the version of the on-disk JSON document.
const SchemaVersion = 1

const (
	// DefaultMaxRooms bounds how many room histories are retained in the file.
	DefaultMaxRooms = 100
	// DefaultMaxRecordsPerRoom bounds how many completed rounds are retained per
	// room.
	DefaultMaxRecordsPerRoom = 200
)

// Result values for a completed round.
const (
	ResultWin  = "win"
	ResultLoss = "loss"
)

// PointAward is the number of points a named player earned in a round.
type PointAward struct {
	Name   string `json:"name"`
	Points int    `json:"points"`
}

// Record describes one completed round. It deliberately stores display names
// rather than player IDs because IDs are regenerated when the server restarts.
type Record struct {
	Round      int          `json:"round"`
	Word       string       `json:"word"`
	Result     string       `json:"result"`
	WinnerID   string       `json:"winnerId,omitempty"`
	WinnerName string       `json:"winnerName,omitempty"`
	Artists    []string     `json:"artists,omitempty"`
	Guessers   []string     `json:"guessers,omitempty"`
	Points     []PointAward `json:"points,omitempty"`
	EndedAt    time.Time    `json:"endedAt"`
}

// RoomHistory is the persisted history for a single room code.
type RoomHistory struct {
	Records   []Record  `json:"records"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type fileData struct {
	Version int                    `json:"version"`
	Rooms   map[string]RoomHistory `json:"rooms"`
}

// Store is a concurrency-safe per-room round-history store. A Store with an
// empty path keeps history in memory only.
type Store struct {
	mu                sync.Mutex
	path              string
	maxRooms          int
	maxRecordsPerRoom int
	rooms             map[string]RoomHistory
}

// Option customizes a Store.
type Option func(*Store)

// WithLimits overrides the default room and per-room record caps. Values <= 0
// keep the corresponding default.
func WithLimits(maxRooms, maxRecordsPerRoom int) Option {
	return func(s *Store) {
		if maxRooms > 0 {
			s.maxRooms = maxRooms
		}
		if maxRecordsPerRoom > 0 {
			s.maxRecordsPerRoom = maxRecordsPerRoom
		}
	}
}

// Open creates a Store backed by path. An empty path creates a memory-only
// store. A missing file is not an error. If the file exists but cannot be read
// or parsed, Open returns an empty, usable Store together with a non-nil error
// so the caller can log it and keep running.
func Open(path string, opts ...Option) (*Store, error) {
	s := &Store{
		path:              path,
		maxRooms:          DefaultMaxRooms,
		maxRecordsPerRoom: DefaultMaxRecordsPerRoom,
		rooms:             make(map[string]RoomHistory),
	}
	for _, opt := range opts {
		opt(s)
	}
	if path == "" {
		return s, nil
	}
	if err := s.load(); err != nil {
		return s, err
	}
	return s, nil
}

// Path returns the backing file path ("" for memory-only stores).
func (s *Store) Path() string {
	return s.path
}

// Append records a completed round for room and persists the updated history.
// A record with the same round number replaces the existing one, so a retried
// end-of-round cannot create duplicates. The returned error only describes a
// persistence failure; the record is still kept in memory.
func (s *Store) Append(room string, rec Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if rec.EndedAt.IsZero() {
		rec.EndedAt = time.Now().UTC()
	}
	rec = cloneRecord(rec)

	rh := s.rooms[room]
	replaced := false
	for i := range rh.Records {
		if rh.Records[i].Round == rec.Round {
			rh.Records[i] = rec
			replaced = true
			break
		}
	}
	if !replaced {
		rh.Records = append(rh.Records, rec)
	}
	if len(rh.Records) > s.maxRecordsPerRoom {
		rh.Records = append([]Record(nil), rh.Records[len(rh.Records)-s.maxRecordsPerRoom:]...)
	}
	rh.UpdatedAt = time.Now().UTC()
	s.rooms[room] = rh

	s.pruneRoomsLocked()
	return s.saveLocked()
}

// Records returns up to limit completed rounds for room, newest first. A limit
// <= 0 returns every retained record.
func (s *Store) Records(room string, limit int) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()

	rh := s.rooms[room]
	if len(rh.Records) == 0 {
		return nil
	}
	n := len(rh.Records)
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]Record, 0, n)
	for i := len(rh.Records) - 1; i >= len(rh.Records)-n; i-- {
		out = append(out, cloneRecord(rh.Records[i]))
	}
	return out
}

// Rooms returns the number of rooms currently retained.
func (s *Store) Rooms() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rooms)
}

// Save writes the current history to disk. It is a no-op for memory-only
// stores.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("history: read %s: %w", s.path, err)
	}
	if len(data) == 0 {
		return nil
	}
	var fd fileData
	if err := json.Unmarshal(data, &fd); err != nil {
		return fmt.Errorf("history: parse %s: %w", s.path, err)
	}
	if fd.Version != 0 && fd.Version != SchemaVersion {
		return fmt.Errorf("history: unsupported schema version %d in %s", fd.Version, s.path)
	}

	rooms := make(map[string]RoomHistory, len(fd.Rooms))
	for code, rh := range fd.Rooms {
		if code == "" || len(rh.Records) == 0 {
			continue
		}
		rh.Records = cloneRecords(rh.Records)
		if len(rh.Records) > s.maxRecordsPerRoom {
			rh.Records = append([]Record(nil), rh.Records[len(rh.Records)-s.maxRecordsPerRoom:]...)
		}
		rooms[code] = rh
	}
	s.rooms = rooms
	s.pruneRoomsLocked()
	return nil
}

func (s *Store) pruneRoomsLocked() {
	if len(s.rooms) <= s.maxRooms {
		return
	}
	type roomAge struct {
		code string
		at   time.Time
	}
	ages := make([]roomAge, 0, len(s.rooms))
	for code, rh := range s.rooms {
		ages = append(ages, roomAge{code: code, at: rh.UpdatedAt})
	}
	sort.Slice(ages, func(i, j int) bool {
		if ages[i].at.Equal(ages[j].at) {
			return ages[i].code < ages[j].code
		}
		return ages[i].at.Before(ages[j].at)
	})
	for _, age := range ages[:len(ages)-s.maxRooms] {
		delete(s.rooms, age.code)
	}
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	fd := fileData{Version: SchemaVersion, Rooms: s.rooms}
	data, err := json.Marshal(fd)
	if err != nil {
		return fmt.Errorf("history: marshal: %w", err)
	}

	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("history: create dir %s: %w", dir, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".doodle-history-*.tmp")
	if err != nil {
		return fmt.Errorf("history: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("history: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("history: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("history: close temp file: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("history: chmod temp file: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("history: replace %s: %w", s.path, err)
	}
	return nil
}

func cloneRecords(in []Record) []Record {
	if in == nil {
		return nil
	}
	out := make([]Record, len(in))
	for i, rec := range in {
		out[i] = cloneRecord(rec)
	}
	return out
}

func cloneRecord(rec Record) Record {
	rec.Artists = append([]string(nil), rec.Artists...)
	rec.Guessers = append([]string(nil), rec.Guessers...)
	rec.Points = append([]PointAward(nil), rec.Points...)
	return rec
}
