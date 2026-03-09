package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/Tiryoh/entireio-local/viewer/internal/api"
)

func main() {
	port := flag.Int("port", 8080, "HTTP listen port")
	repoPath := flag.String("repo", ".", "Path to the git repository")
	flag.Parse()

	if _, err := os.Stat(*repoPath); err != nil {
		log.Fatalf("repository path %q not found: %v", *repoPath, err)
	}

	mux := http.NewServeMux()

	// API routes.
	h := api.NewHandler(*repoPath)
	h.Register(mux)

	// Static files (SPA).
	staticDir := http.Dir(staticPath())
	mux.Handle("/", http.FileServer(staticDir))

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("Entire Local Viewer listening on http://localhost%s  (repo: %s)", addr, *repoPath)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

// staticPath resolves the static files directory relative to the binary.
func staticPath() string {
	// When running via `go run`, look in the source tree.
	if _, err := os.Stat("static"); err == nil {
		return "static"
	}
	// Fallback for installed binary next to a static/ dir.
	exe, err := os.Executable()
	if err != nil {
		return "static"
	}
	dir := exe[:len(exe)-len("/entire-local-viewer")]
	candidate := dir + "/static"
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return "static"
}
