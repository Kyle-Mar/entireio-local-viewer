package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Tiryoh/entireio-local/viewer/internal/api"
)

// repoRoot returns the absolute path to the repository root so tests can
// reference the test data committed on entire/checkpoints/v1.
func repoRoot(t *testing.T) string {
	t.Helper()
	// __file__ is viewer/internal/api/handlers_test.go
	// so ../../.. takes us to the repo root.
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	abs, err := filepath.Abs(root)
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	return abs
}

// newTestServer starts an httptest.Server wired to a Handler for the
// test repository (the repo containing this source file itself).
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	h := api.NewHandler(repoRoot(t))
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func getJSON(t *testing.T, srv *httptest.Server, path string, out any) *http.Response {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatalf("decode JSON from %s: %v", path, err)
	}
	return resp
}

// ─── /api/status ──────────────────────────────────────────────────────────────

func TestHandleStatus(t *testing.T) {
	srv := newTestServer(t)

	var result struct {
		RepoPath       string `json:"repo_path"`
		HasCheckpoints bool   `json:"has_checkpoints"`
		CurrentBranch  string `json:"current_branch"`
	}
	resp := getJSON(t, srv, "/api/status", &result)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if result.RepoPath == "" {
		t.Error("repo_path is empty")
	}
	if !result.HasCheckpoints {
		t.Error("expected has_checkpoints=true")
	}
}

// ─── /api/branches ────────────────────────────────────────────────────────────

func TestHandleBranches(t *testing.T) {
	srv := newTestServer(t)

	var branches []string
	resp := getJSON(t, srv, "/api/branches", &branches)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if len(branches) == 0 {
		t.Fatal("expected at least one branch")
	}
	// entire/checkpoints/v1 should NOT appear in the list.
	for _, b := range branches {
		if b == "entire/checkpoints/v1" {
			t.Errorf("branch list should exclude entire/checkpoints/v1, but found it: %v", branches)
		}
	}
}

// ─── /api/commits ─────────────────────────────────────────────────────────────

func TestHandleCommits(t *testing.T) {
	srv := newTestServer(t)

	var commits []struct {
		Hash         string `json:"hash"`
		ShortHash    string `json:"short_hash"`
		Subject      string `json:"subject"`
		CheckpointID string `json:"checkpoint_id"`
		Attribution  string `json:"attribution"`
	}
	resp := getJSON(t, srv, "/api/commits?branch=main", &commits)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if len(commits) == 0 {
		t.Fatal("expected commits on main branch")
	}

	// Validate that at least one commit has a checkpoint.
	foundCheckpoint := false
	for _, c := range commits {
		if c.Hash == "" || c.ShortHash == "" {
			t.Errorf("commit missing hash: %+v", c)
		}
		if c.CheckpointID != "" {
			foundCheckpoint = true
		}
	}
	if !foundCheckpoint {
		t.Error("expected at least one commit with a checkpoint_id")
	}
}

func TestHandleCommits_UnknownBranch(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Get(srv.URL + "/api/commits?branch=nonexistent-branch-xyz")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	// May return 500 or an empty list; either is acceptable — just not a panic.
	if resp.StatusCode == 0 {
		t.Fatal("expected a non-zero status code")
	}
}

// ─── /api/session/<checkpointID> ──────────────────────────────────────────────

func TestHandleSession(t *testing.T) {
	srv := newTestServer(t)

	var session struct {
		CheckpointID string `json:"checkpoint_id"`
		FilesTouched []string `json:"files_touched"`
		TokenUsage   *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
			APICallCount int `json:"api_call_count"`
		} `json:"token_usage"`
		Sessions []struct {
			Index  int    `json:"index"`
			Prompt string `json:"prompt"`
		} `json:"sessions"`
	}
	resp := getJSON(t, srv, "/api/session/bb22cc33dd44", &session)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if session.CheckpointID != "bb22cc33dd44" {
		t.Errorf("expected checkpoint_id=bb22cc33dd44, got %q", session.CheckpointID)
	}
	if len(session.FilesTouched) == 0 {
		t.Error("expected files_touched to be non-empty")
	}
	if session.TokenUsage == nil {
		t.Error("expected token_usage to be present")
	} else {
		if session.TokenUsage.InputTokens <= 0 {
			t.Errorf("expected positive input_tokens, got %d", session.TokenUsage.InputTokens)
		}
	}
}

func TestHandleSession_NotFound(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Get(srv.URL + "/api/session/000000000000")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
}

// ─── /api/transcript/<checkpointID>/<sessionIndex> ────────────────────────────

func TestHandleTranscript(t *testing.T) {
	srv := newTestServer(t)

	var result struct {
		CheckpointID string `json:"checkpoint_id"`
		SessionIndex int    `json:"session_index"`
		Agent        string `json:"agent"`
		Messages     []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	resp := getJSON(t, srv, "/api/transcript/bb22cc33dd44/0", &result)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if result.CheckpointID != "bb22cc33dd44" {
		t.Errorf("expected checkpoint_id=bb22cc33dd44, got %q", result.CheckpointID)
	}
	if len(result.Messages) == 0 {
		t.Error("expected at least one message in transcript")
	}
	// Ensure the transcript was parsed properly (not returned as "raw").
	for _, m := range result.Messages {
		if m.Role == "raw" {
			t.Errorf("transcript returned as raw — parser may have failed. Content: %s", m.Content[:min(len(m.Content), 200)])
		}
	}
}

func TestHandleTranscript_NotFound(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Get(srv.URL + "/api/transcript/000000000000/0")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
}

// ─── /api/diff/<hash> ─────────────────────────────────────────────────────────

func TestHandleDiff(t *testing.T) {
	srv := newTestServer(t)

	// Fetch commits first to get a real hash.
	var commits []struct {
		Hash string `json:"hash"`
	}
	getJSON(t, srv, "/api/commits?branch=main", &commits)
	if len(commits) == 0 {
		t.Fatal("no commits to diff")
	}

	hash := commits[0].Hash

	var result struct {
		Hash string `json:"hash"`
		Diff string `json:"diff"`
	}
	resp := getJSON(t, srv, "/api/diff/"+hash, &result)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if result.Hash != hash {
		t.Errorf("expected hash=%s, got %s", hash, result.Hash)
	}
	// Diff text should contain unified diff markers.
	if !strings.Contains(result.Diff, "diff --git") {
		t.Errorf("expected 'diff --git' in diff output, got: %s", result.Diff[:min(len(result.Diff), 200)])
	}
}

func TestHandleDiff_NotFound(t *testing.T) {
	srv := newTestServer(t)

	resp, err := http.Get(srv.URL + "/api/diff/0000000000000000000000000000000000000000")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
}

// ─── Method not allowed ───────────────────────────────────────────────────────

func TestMethodNotAllowed(t *testing.T) {
	srv := newTestServer(t)

	endpoints := []string{
		"/api/status",
		"/api/branches",
		"/api/commits",
	}
	for _, ep := range endpoints {
		resp, err := http.Post(srv.URL+ep, "application/json", nil)
		if err != nil {
			t.Fatalf("POST %s: %v", ep, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: expected 405, got %d", ep, resp.StatusCode)
		}
	}
}

// min is a helper for Go versions that don't have built-in min for ints.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
