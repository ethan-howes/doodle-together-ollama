package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"doodle-together/internal/server"
)

func main() {
	addr := flag.String("addr", envOr("ADDR", ":8080"), "HTTP listen address")
	roundDuration := flag.Duration("round", 90*time.Second, "round length")
	intermission := flag.Duration("intermission", 5*time.Second, "pause between rounds")
	dataFile := flag.String("data", envOr("DATA_FILE", "doodle-data.json"), "path to the round-history file (empty disables persistence)")
	flag.Parse()

	srv := server.New(server.Config{
		RoundDuration: *roundDuration,
		Intermission:  *intermission,
		DataFile:      *dataFile,
	})
	defer srv.Close()

	log.Printf("Doodle Together listening on http://localhost%s", *addr)
	if err := http.ListenAndServe(*addr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
