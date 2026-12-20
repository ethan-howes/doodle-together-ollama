package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func tempPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "history.json")
}

func rec(round int, word string) Record {
	return Record{
		Round:      round,
		Word:       word,
		Result:     ResultWin,
		WinnerID:   "p1",
		WinnerName: "Alice",
		Artists:    []string{"Bob", "Carol"},
		Guessers:   []string{"Alice"},
		Points:     []PointAward{{Name: "Alice", Points: 2}, {Name: "Bob", Points: 1}},
		EndedAt:    time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func TestAppendAndRecordsNewestFirst(t *testing.T) {
	s, err := Open(tempPath(t))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if err := s.Append("ROOM1", rec(i, "word"+string(rune('0'+i)))); err != nil {
			t.Fatalf("Append round %d: %v", i, err)
		}
	}

	all := s.Records("ROOM1", 0)
	if len(all) != 3 {
		t.Fatalf("Records = %d, want 3", len(all))
	}
	for i, want := range []int{3, 2, 1} {
		if all[i].Round != want {
			t.Errorf("record %d round = %d, want %d", i, all[i].Round, want)
		}
	}
	limited := s.Records("ROOM1", 2)
	if len(limited) != 2 || limited[0].Round != 3 || limited[1].Round != 2 {
		t.Fatalf("limited records = %+v", limited)
	}
	if got := s.Records("UNKNOWN", 0); got != nil {
		t.Fatalf("unknown room records = %+v, want nil", got)
	}
	if s.Rooms() != 1 {
		t.Fatalf("rooms = %d, want 1", s.Rooms())
	}
}

func TestAppendSameRoundReplaces(t *testing.T) {
	s, _ := Open("")
	_ = s.Append("R", rec(1, "pizza"))
	_ = s.Append("R", rec(1, "owl"))
	got := s.Records("R", 0)
	if len(got) != 1 {
		t.Fatalf("records = %d, want 1 (upsert)", len(got))
	}
	if got[0].Word != "owl" {
		t.Fatalf("word = %q, want owl", got[0].Word)
	}
}

func TestRecordCapsAndRoomPruning(t *testing.T) {
	path := tempPath(t)
	s, err := Open(path, WithLimits(2, 3))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := 1; i <= 5; i++ {
		if err := s.Append("A", rec(i, "w")); err != nil {
			t.Fatalf("append A%d: %v", i, err)
		}
	}
	got := s.Records("A", 0)
	if len(got) != 3 || got[0].Round != 5 || got[2].Round != 3 {
		t.Fatalf("capped records = %+v", got)
	}

	time.Sleep(2 * time.Millisecond)
	if err := s.Append("B", rec(1, "w")); err != nil {
		t.Fatalf("append B: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := s.Append("C", rec(1, "w")); err != nil {
		t.Fatalf("append C: %v", err)
	}
	if s.Rooms() != 2 {
		t.Fatalf("rooms = %d, want 2", s.Rooms())
	}
	if s.Records("A", 0) != nil {
		t.Error("oldest room A should have been pruned")
	}
	if s.Records("C", 0) == nil || s.Records("B", 0) == nil {
		t.Error("newest rooms should be retained")
	}

	// Reloading applies the same caps and keeps the retained rooms.
	s2, err := Open(path, WithLimits(2, 3))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if s2.Rooms() != 2 {
		t.Fatalf("reloaded rooms = %d, want 2", s2.Rooms())
	}
	if s2.Records("A", 0) != nil {
		t.Error("pruned room A came back after reload")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := tempPath(t)
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := rec(7, "watermelon")
	want.Result = ResultLoss
	want.WinnerID = ""
	want.WinnerName = ""
	if err := s.Append("ROOM1", want); err != nil {
		t.Fatalf("Append: %v", err)
	}

	// Mutating the returned copy must not affect the store.
	got := s.Records("ROOM1", 0)
	got[0].Artists[0] = "Mallory"

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	loaded := s2.Records("ROOM1", 0)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d records, want 1", len(loaded))
	}
	l := loaded[0]
	if l.Round != 7 || l.Word != "watermelon" || l.Result != ResultLoss {
		t.Fatalf("loaded record = %+v", l)
	}
	if len(l.Artists) != 2 || l.Artists[0] != "Bob" {
		t.Fatalf("loaded artists = %+v", l.Artists)
	}
	if len(l.Points) != 2 || l.Points[0].Name != "Alice" || l.Points[0].Points != 2 {
		t.Fatalf("loaded points = %+v", l.Points)
	}
	if !l.EndedAt.Equal(want.EndedAt) {
		t.Fatalf("endedAt = %v, want %v", l.EndedAt, want.EndedAt)
	}

	// On-disk shape is versioned.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	var fd fileData
	if err := json.Unmarshal(data, &fd); err != nil {
		t.Fatalf("parse file: %v", err)
	}
	if fd.Version != SchemaVersion {
		t.Fatalf("version = %d, want %d", fd.Version, SchemaVersion)
	}
	if _, ok := fd.Rooms["ROOM1"]; !ok {
		t.Fatalf("room missing from file: %+v", fd.Rooms)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat history file: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("history file mode = %o, want 644", info.Mode().Perm())
	}
}

func TestLoadIgnoresEmptyRooms(t *testing.T) {
	path := tempPath(t)
	raw := `{"version":1,"rooms":{"EMPTY":{"records":[],"updatedAt":"2026-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if s.Rooms() != 0 {
		t.Fatalf("rooms = %d, want 0", s.Rooms())
	}
}

func TestMissingFileStartsEmpty(t *testing.T) {
	path := tempPath(t)
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open missing file: %v", err)
	}
	if got := s.Records("R", 0); got != nil {
		t.Fatalf("records = %+v, want nil", got)
	}
	if err := s.Append("R", rec(1, "pizza")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file to be created: %v", err)
	}
}

func TestEmptyFileStartsEmpty(t *testing.T) {
	path := tempPath(t)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open empty file: %v", err)
	}
	if s.Records("R", 0) != nil {
		t.Fatal("expected no records")
	}
}

func TestCorruptFileIsToleratedAndReplaced(t *testing.T) {
	path := tempPath(t)
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err == nil {
		t.Fatal("expected an error describing the corrupt file")
	}
	if got := s.Records("R", 0); got != nil {
		t.Fatalf("records = %+v, want nil", got)
	}
	if err := s.Append("R", rec(1, "pizza")); err != nil {
		t.Fatalf("Append after corrupt load: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen after replacement: %v", err)
	}
	if got := s2.Records("R", 0); len(got) != 1 || got[0].Word != "pizza" {
		t.Fatalf("replaced history = %+v", got)
	}
}

func TestUnsupportedVersionIsRejected(t *testing.T) {
	path := tempPath(t)
	if err := os.WriteFile(path, []byte(`{"version":99,"rooms":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("expected unsupported version error")
	}
}

func TestUnreadablePathIsTolerated(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir) // a directory cannot be read as a file
	if err == nil {
		t.Fatal("expected an error for a directory path")
	}
	// The store is still usable in memory.
	if err := s.Append("R", rec(1, "pizza")); err == nil {
		t.Fatal("expected save error for directory path")
	}
	if got := s.Records("R", 0); len(got) != 1 {
		t.Fatalf("in-memory records = %+v", got)
	}
}

func TestMemoryOnlyStore(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatalf("Open memory-only: %v", err)
	}
	if s.Path() != "" {
		t.Fatalf("path = %q, want empty", s.Path())
	}
	if err := s.Append("R", rec(1, "pizza")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := s.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := s.Records("R", 0); len(got) != 1 {
		t.Fatalf("records = %+v", got)
	}
}

func TestConcurrentAccess(t *testing.T) {
	s, err := Open("", WithLimits(10, 50))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			room := "R" + string(rune('A'+i%3))
			for j := 1; j <= 20; j++ {
				_ = s.Append(room, rec(j, "w"))
				_ = s.Records(room, 5)
				_ = s.Rooms()
			}
		}(i)
	}
	wg.Wait()
	for _, room := range []string{"RA", "RB", "RC"} {
		got := s.Records(room, 0)
		if len(got) != 20 {
			t.Errorf("%s records = %d, want 20", room, len(got))
		}
	}
}
