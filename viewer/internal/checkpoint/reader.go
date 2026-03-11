package checkpoint

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Tiryoh/entireio-local/viewer/internal/git"
)

// TokenUsage mirrors the Entire CLI agent.TokenUsage structure.
type TokenUsage struct {
	InputTokens         int         `json:"input_tokens"`
	CacheCreationTokens int         `json:"cache_creation_tokens"`
	CacheReadTokens     int         `json:"cache_read_tokens"`
	OutputTokens        int         `json:"output_tokens"`
	APICallCount        int         `json:"api_call_count"`
	SubagentTokens      *TokenUsage `json:"subagent_tokens,omitempty"`
}

// SessionFilePaths mirrors the Entire CLI checkpoint.SessionFilePaths.
// Each field is an absolute path within the checkpoints branch tree.
type SessionFilePaths struct {
	Metadata    string `json:"metadata"`
	Transcript  string `json:"transcript"`
	ContentHash string `json:"content_hash"`
	Prompt      string `json:"prompt"`
}

// CheckpointSummary is stored at <id[:2]>/<id[2:]>/metadata.json on entire/checkpoints/v1.
// Mirrors the Entire CLI checkpoint.CheckpointSummary.
type CheckpointSummary struct {
	CLIVersion       string             `json:"cli_version,omitempty"`
	CheckpointID     string             `json:"checkpoint_id"`
	Strategy         string             `json:"strategy"`
	Branch           string             `json:"branch,omitempty"`
	CheckpointsCount int                `json:"checkpoints_count"`
	FilesTouched     []string           `json:"files_touched"`
	Sessions         []SessionFilePaths `json:"sessions"`
	TokenUsage       *TokenUsage        `json:"token_usage,omitempty"`
}

// CommittedMetadata is stored at <id[:2]>/<id[2:]>/<n>/metadata.json.
// Mirrors the Entire CLI checkpoint.CommittedMetadata (subset of fields we care about).
type CommittedMetadata struct {
	SessionID                string      `json:"session_id"`
	Strategy                 string      `json:"strategy"`
	Branch                   string      `json:"branch"`
	Agent                    string      `json:"agent,omitempty"`
	Model                    string      `json:"model,omitempty"`
	TokenUsage               *TokenUsage `json:"token_usage,omitempty"`
	CheckpointTranscriptStart int        `json:"checkpoint_transcript_start,omitempty"`
}

// SessionDetail holds all data for one session entry within a checkpoint.
type SessionDetail struct {
	Index    int                `json:"index"`
	Metadata *CommittedMetadata `json:"metadata"`
	Prompt   string             `json:"prompt"`
}

// Reader reads checkpoint data from the git repository.
type Reader struct {
	git *git.Reader
}

func NewReader(gr *git.Reader) *Reader {
	return &Reader{git: gr}
}

// GetSummary fetches the CheckpointSummary for a given checkpoint ID.
func (r *Reader) GetSummary(checkpointID string) (*CheckpointSummary, error) {
	path := git.CheckpointPath(checkpointID) + "/metadata.json"
	data, err := r.git.ShowFile(git.CheckpointsRef, path)
	if err != nil {
		return nil, fmt.Errorf("get checkpoint summary %s: %w", checkpointID, err)
	}
	var summary CheckpointSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		return nil, fmt.Errorf("parse checkpoint summary %s: %w", checkpointID, err)
	}
	return &summary, nil
}

// GetSessionDetails fetches all session metadata entries for a checkpoint.
// It uses the Sessions array from CheckpointSummary to determine paths.
func (r *Reader) GetSessionDetails(checkpointID string, sessionCount int) ([]SessionDetail, error) {
	base := git.CheckpointPath(checkpointID)
	var details []SessionDetail
	for i := range sessionCount {
		idxStr := strconv.Itoa(i)
		metaPath := base + "/" + idxStr + "/metadata.json"
		metaData, err := r.git.ShowFile(git.CheckpointsRef, metaPath)
		if err != nil {
			// Older format may not have per-session metadata; skip.
			details = append(details, SessionDetail{Index: i})
			continue
		}
		var meta CommittedMetadata
		_ = json.Unmarshal(metaData, &meta)

		promptPath := base + "/" + idxStr + "/prompt.txt"
		promptData, _ := r.git.ShowFile(git.CheckpointsRef, promptPath)

		details = append(details, SessionDetail{
			Index:    i,
			Metadata: &meta,
			Prompt:   string(promptData),
		})
	}
	return details, nil
}

// GetTranscriptRaw fetches the raw full.jsonl bytes for a session.
// It tries the standard indexed path first, then falls back to the path stored
// in the SessionFilePaths.Transcript field (for forward compatibility).
func (r *Reader) GetTranscriptRaw(checkpointID string, sessionIndex int) ([]byte, error) {
	// Primary: indexed path <id[:2]>/<id[2:]>/<index>/full.jsonl
	path := fmt.Sprintf("%s/%d/full.jsonl", git.CheckpointPath(checkpointID), sessionIndex)
	data, err := r.git.ShowFile(git.CheckpointsRef, path)
	if err == nil {
		return data, nil
	}

	// Fallback: try path from SessionFilePaths.Transcript if available.
	summary, summaryErr := r.GetSummary(checkpointID)
	if summaryErr == nil && sessionIndex < len(summary.Sessions) {
		transcriptPath := strings.TrimPrefix(summary.Sessions[sessionIndex].Transcript, "/")
		if transcriptPath != "" && transcriptPath != path {
			if data2, err2 := r.git.ShowFile(git.CheckpointsRef, transcriptPath); err2 == nil {
				return data2, nil
			}
		}
	}

	return nil, fmt.Errorf("get transcript %s[%d]: %w", checkpointID, sessionIndex, err)
}
