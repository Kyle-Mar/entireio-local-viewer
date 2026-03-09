package git

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Commit represents a git commit with optional Entire metadata.
type Commit struct {
	Hash         string    `json:"hash"`
	ShortHash    string    `json:"short_hash"`
	Subject      string    `json:"subject"`
	Author       string    `json:"author"`
	AuthorEmail  string    `json:"author_email"`
	Timestamp    time.Time `json:"timestamp"`
	CheckpointID string    `json:"checkpoint_id,omitempty"` // empty if no session
	Attribution  string    `json:"attribution,omitempty"`
}

// Reader reads git repository data using git CLI.
// All metadata operations run against a bare clone in /tmp so that
// checkout state (branch switches, index writes) in the working repo
// never interfere with the viewer or with ongoing `entire` activity.
type Reader struct {
	RepoPath string // original working repo (used for diff/log against working tree)
	barePath string // bare clone under /tmp (used for ShowFile, ListBranches, etc.)
	bareOnce sync.Once
	bareErr  error
}

func NewReader(repoPath string) *Reader {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		abs = repoPath
	}
	r := &Reader{RepoPath: abs}
	// Initialise bare clone eagerly so errors surface at startup.
	r.bareOnce.Do(r.initBare)
	return r
}

// initBare creates (or refreshes) a bare clone of the repo under /tmp.
func (r *Reader) initBare() {
	// Use a stable directory name derived from the repo path.
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(r.RepoPath)
	if len(safe) > 80 {
		safe = safe[len(safe)-80:]
	}
	dir := filepath.Join(os.TempDir(), "entireio-local-bare-"+safe)

	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		// Bare clone already exists — just fetch to refresh it.
		if out, ferr := runIn(dir, "git", "fetch", "--all", "--quiet"); ferr != nil {
			log.Printf("bare fetch warning: %v %s", ferr, out)
		}
		r.barePath = dir
		return
	}

	// Create a new bare clone.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.bareErr = fmt.Errorf("create bare dir %s: %w", dir, err)
		return
	}
	if out, err := runIn("", "git", "clone", "--bare", "--local", r.RepoPath, dir); err != nil {
		r.bareErr = fmt.Errorf("git clone --bare: %w\n%s", err, out)
		return
	}
	r.barePath = dir
}

// refreshBare re-fetches the bare clone to pick up new commits.
func (r *Reader) refreshBare() {
	if r.barePath == "" {
		return
	}
	if out, err := runIn(r.barePath, "git", "fetch", "--all", "--quiet"); err != nil {
		log.Printf("bare fetch warning: %v %s", err, out)
	}
}

// run executes a git command in the working repo directory.
func (r *Reader) run(args ...string) (string, error) {
	out, err := runIn(r.RepoPath, "git", args...)
	return out, err
}

// runBare executes a git command in the bare clone directory.
// Falls back to the working repo if the bare clone is unavailable.
func (r *Reader) runBare(args ...string) (string, error) {
	if r.bareErr != nil || r.barePath == "" {
		return r.run(args...)
	}
	return runIn(r.barePath, "git", args...)
}

// runIn runs a command in the given directory (empty string = inherit cwd).
func runIn(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimRight(stdout.String(), "\n"), nil
}

// ListBranches returns all local branches (excludes entire/checkpoints/v1).
func (r *Reader) ListBranches() ([]string, error) {
	r.refreshBare()
	out, err := r.runBare("branch", "--format=%(refname:short)")
	if err != nil {
		// Fallback: try working repo
		out, err = r.run("branch", "--format=%(refname:short)")
		if err != nil {
			return nil, err
		}
	}
	var branches []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "entire/checkpoints/v1" {
			continue
		}
		branches = append(branches, line)
	}
	return branches, nil
}

// CurrentBranch returns the currently checked out branch name.
func (r *Reader) CurrentBranch() (string, error) {
	out, err := r.run("rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "main", nil
	}
	return strings.TrimSpace(out), nil
}

// HasCheckpointsBranch checks if entire/checkpoints/v1 exists.
func (r *Reader) HasCheckpointsBranch() bool {
	_, err := r.runBare("rev-parse", "--verify", "entire/checkpoints/v1")
	if err != nil {
		_, err = r.run("rev-parse", "--verify", "entire/checkpoints/v1")
	}
	return err == nil
}

// ListCommits returns commits for a branch with Entire trailers parsed.
// Uses a single git log call with a field separator to avoid multiple round-trips.
func (r *Reader) ListCommits(branch string) ([]Commit, error) {
	r.refreshBare()
	// Use record separator (ASCII 30 = \x1e) between records and field separator (ASCII 31 = \x1f).
	// We avoid NUL (\x00) since exec.Command splits on it.
	// Format: hash RS shorthash RS author RS email RS unix RS subject RS body RS
	const recSep = "\x1e"
	const fldSep = "\x1f"
	fmtStr := "%H" + fldSep + "%ae" + fldSep + "%an" + fldSep + "%at" + fldSep + "%s" + fldSep + "%b" + recSep

	out, err := r.runBare("log", branch, "--format="+fmtStr, "--")
	if err != nil {
		// fallback to working repo
		out, err = r.run("log", branch, "--format="+fmtStr, "--")
		if err != nil {
			return nil, fmt.Errorf("list commits on %s: %w", branch, err)
		}
	}

	var commits []Commit
	for _, record := range strings.Split(out, recSep) {
		record = strings.TrimSpace(record)
		if record == "" {
			continue
		}
		parts := strings.SplitN(record, fldSep, 6)
		if len(parts) < 5 {
			continue
		}
		hash := strings.TrimSpace(parts[0])
		email := strings.TrimSpace(parts[1])
		author := strings.TrimSpace(parts[2])
		tsStr := strings.TrimSpace(parts[3])
		subject := strings.TrimSpace(parts[4])
		body := ""
		if len(parts) == 6 {
			body = parts[5]
		}

		ts, _ := strconv.ParseInt(tsStr, 10, 64)
		shortHash := hash
		if len(hash) >= 7 {
			shortHash = hash[:7]
		}

		c := Commit{
			Hash:        hash,
			ShortHash:   shortHash,
			Subject:     subject,
			Author:      author,
			AuthorEmail: email,
			Timestamp:   time.Unix(ts, 0).UTC(),
		}
		parseTrailers(body, &c)
		commits = append(commits, c)
	}
	return commits, nil
}

// parseTrailers extracts Entire-Checkpoint and Entire-Attribution from commit body.
func parseTrailers(body string, c *Commit) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "Entire-Checkpoint:"); ok {
			c.CheckpointID = strings.TrimSpace(after)
		}
		if after, ok := strings.CutPrefix(line, "Entire-Attribution:"); ok {
			c.Attribution = strings.TrimSpace(after)
		}
	}
}

// ShowFile reads a file from a specific ref in the git object store.
// Runs against the bare clone to avoid working tree interference.
// ref example: "entire/checkpoints/v1"
// path example: "a3/b2c4d5e6f7/metadata.json"
func (r *Reader) ShowFile(ref, path string) ([]byte, error) {
	r.refreshBare()
	dir := r.barePath
	if dir == "" {
		dir = r.RepoPath
	}
	cmd := exec.Command("git", "show", fmt.Sprintf("%s:%s", ref, path))
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// fallback to working repo
		cmd2 := exec.Command("git", "show", fmt.Sprintf("%s:%s", ref, path))
		cmd2.Dir = r.RepoPath
		var stdout2, stderr2 bytes.Buffer
		cmd2.Stdout = &stdout2
		cmd2.Stderr = &stderr2
		if err2 := cmd2.Run(); err2 != nil {
			return nil, fmt.Errorf("git show %s:%s: %w\n%s", ref, path, err, stderr.String())
		}
		return stdout2.Bytes(), nil
	}
	return stdout.Bytes(), nil
}

// DiffCommit returns the unified diff for a commit against its first parent.
// Returns the raw diff output as a string.
func (r *Reader) DiffCommit(hash string) (string, error) {
	r.refreshBare()
	// Try bare clone first (no working tree interference).
	out, err := r.runBare("diff-tree", "--no-commit-id", "-p", "-M", "--stat", hash)
	if err != nil {
		out, err = r.run("diff-tree", "--no-commit-id", "-p", "-M", "--stat", hash)
		if err != nil {
			return "", fmt.Errorf("diff commit %s: %w", hash, err)
		}
	}
	return out, nil
}

// CheckpointsRef is the branch that stores session metadata.
const CheckpointsRef = "entire/checkpoints/v1"

// CheckpointPath converts a checkpoint ID (12 hex chars) to its tree path.
// e.g. "a3b2c4d5e6f7" -> "a3/b2c4d5e6f7"
func CheckpointPath(id string) string {
	if len(id) < 2 {
		return id
	}
	return id[:2] + "/" + id[2:]
}
