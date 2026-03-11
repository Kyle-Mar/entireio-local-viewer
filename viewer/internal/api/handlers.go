package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tiryoh/entireio-local/viewer/internal/checkpoint"
	gitpkg "github.com/Tiryoh/entireio-local/viewer/internal/git"
	"github.com/Tiryoh/entireio-local/viewer/internal/transcript"
)

// Handler holds the dependencies for all API endpoints.
type Handler struct {
	git        *gitpkg.Reader
	checkpoint *checkpoint.Reader
}

func NewHandler(repoPath string) *Handler {
	gr := gitpkg.NewReader(repoPath)
	cr := checkpoint.NewReader(gr)
	return &Handler{git: gr, checkpoint: cr}
}

// Register attaches all routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("/api/branches", h.handleBranches)
	mux.HandleFunc("/api/commits", h.handleCommits)
	mux.HandleFunc("/api/session/", h.handleSession)
	mux.HandleFunc("/api/transcript/", h.handleTranscript)
	mux.HandleFunc("/api/diff/", h.handleDiff)
	mux.HandleFunc("/api/status", h.handleStatus)
}

// ─── /api/status ──────────────────────────────────────────────────────────────

type statusResponse struct {
	RepoPath           string `json:"repo_path"`
	HasCheckpoints     bool   `json:"has_checkpoints"`
	CurrentBranch      string `json:"current_branch"`
}

func (h *Handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	branch, _ := h.git.CurrentBranch()
	writeJSON(w, statusResponse{
		RepoPath:       h.git.RepoPath,
		HasCheckpoints: h.git.HasCheckpointsBranch(),
		CurrentBranch:  branch,
	})
}

// ─── /api/branches ────────────────────────────────────────────────────────────

func (h *Handler) handleBranches(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	branches, err := h.git.ListBranches()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, branches)
}

// ─── /api/commits?branch=<name> ───────────────────────────────────────────────

func (h *Handler) handleCommits(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	branch := r.URL.Query().Get("branch")
	if branch == "" {
		var err error
		branch, err = h.git.CurrentBranch()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	commits, err := h.git.ListCommits(branch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, commits)
}

// ─── /api/session/<checkpointID> ──────────────────────────────────────────────

type sessionResponse struct {
	CheckpointID string                     `json:"checkpoint_id"`
	Strategy     string                     `json:"strategy"`
	Branch       string                     `json:"branch"`
	FilesTouched []string                   `json:"files_touched"`
	TokenUsage   *checkpoint.TokenUsage     `json:"token_usage,omitempty"`
	Sessions     []checkpoint.SessionDetail `json:"sessions"`
}

func (h *Handler) handleSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	checkpointID := strings.TrimPrefix(r.URL.Path, "/api/session/")
	checkpointID = strings.Trim(checkpointID, "/")
	if checkpointID == "" {
		writeError(w, http.StatusBadRequest, "checkpoint id required")
		return
	}

	summary, err := h.checkpoint.GetSummary(checkpointID)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("checkpoint not found: %v", err))
		return
	}

	sessionCount := len(summary.Sessions)
	if sessionCount == 0 {
		sessionCount = 1 // Older format: assume single session at index 0.
	}
	details, _ := h.checkpoint.GetSessionDetails(checkpointID, sessionCount)

	writeJSON(w, sessionResponse{
		CheckpointID: summary.CheckpointID,
		Strategy:     summary.Strategy,
		Branch:       summary.Branch,
		FilesTouched: summary.FilesTouched,
		TokenUsage:   summary.TokenUsage,
		Sessions:     details,
	})
}

// ─── /api/transcript/<checkpointID>/<sessionIndex> ────────────────────────────

type transcriptResponse struct {
	CheckpointID string                 `json:"checkpoint_id"`
	SessionIndex int                    `json:"session_index"`
	Agent        string                 `json:"agent"`
	Messages     []transcript.Message   `json:"messages"`
}

func (h *Handler) handleTranscript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// Path: /api/transcript/<checkpointID>/<sessionIndex>
	path := strings.TrimPrefix(r.URL.Path, "/api/transcript/")
	parts := strings.SplitN(path, "/", 2)
	checkpointID := parts[0]
	sessionIndex := 0
	if len(parts) == 2 && parts[1] != "" {
		var err error
		sessionIndex, err = strconv.Atoi(parts[1])
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid session index")
			return
		}
	}

	// Determine agent hint and transcript start offset from session metadata.
	agentHint := ""
	startOffset := 0
	details, _ := h.checkpoint.GetSessionDetails(checkpointID, sessionIndex+1)
	if len(details) > sessionIndex && details[sessionIndex].Metadata != nil {
		agentHint = details[sessionIndex].Metadata.Agent
		startOffset = details[sessionIndex].Metadata.CheckpointTranscriptStart
	}

	raw, err := h.checkpoint.GetTranscriptRaw(checkpointID, sessionIndex)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("transcript not found: %v", err))
		return
	}

	msgs, err := transcript.ParseTranscript(raw, agentHint, startOffset)
	if err != nil {
		log.Printf("transcript parse error for %s[%d]: %v", checkpointID, sessionIndex, err)
		// Return raw content as a single message as fallback.
		msgs = []transcript.Message{{Role: "raw", Content: string(raw)}}
	}

	writeJSON(w, transcriptResponse{
		CheckpointID: checkpointID,
		SessionIndex: sessionIndex,
		Agent:        agentHint,
		Messages:     msgs,
	})
}

// ─── /api/diff/<commitHash> ───────────────────────────────────────────────────

type diffResponse struct {
	Hash string `json:"hash"`
	Diff string `json:"diff"`
}

func (h *Handler) handleDiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	hash := strings.TrimPrefix(r.URL.Path, "/api/diff/")
	hash = strings.Trim(hash, "/")
	if hash == "" {
		writeError(w, http.StatusBadRequest, "commit hash required")
		return
	}
	diff, err := h.git.DiffCommit(hash)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("diff not found: %v", err))
		return
	}
	writeJSON(w, diffResponse{Hash: hash, Diff: diff})
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("json encode error: %v", err)
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
