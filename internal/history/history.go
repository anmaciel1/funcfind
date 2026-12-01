// Package history finds the git commits that changed a function, using
// `git log -L`, which follows a line range back through history and shows
// how that range changed in each commit, even as code above it moves.
//
// We shell out to git rather than use a Go git library: `-L` line tracking
// is git's own algorithm and isn't available elsewhere, and anyone running
// this tool on a repository has git installed.
package history

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/anmaciel1/function-finder/internal/safetext"
)

// ErrNotRepo means the project isn't inside a git work tree, so there is no
// history to show. Callers should say so rather than treat it as a failure.
var ErrNotRepo = errors.New("not a git repository")

// ErrNotCommitted means the file isn't in HEAD yet, so it has no history.
var ErrNotCommitted = errors.New("file not committed yet")

// Commit is one commit that changed the function's lines.
type Commit struct {
	Hash    string
	Author  string
	Date    string // YYYY-MM-DD
	Subject string
	// Patch is the diff of the function's lines in this commit only.
	Patch string
}

// Separators: \x1e starts a commit, \x1f separates its fields. They're rare
// in commit metadata but not impossible; parse guards against a crafted one.
const format = "--format=\x1e%H\x1f%an\x1f%ad\x1f%s"

// Log returns the commits that changed lines start..end (1-based, inclusive)
// of file, newest first; the last one introduced the function. file is
// relative to root, which must be inside a git work tree.
//
// Line numbers are interpreted in the committed (HEAD) version of the file.
// If the file has uncommitted edits above the function the range is shifted;
// check Dirty and warn.
func Log(root, file string, start, end int) ([]Commit, error) {
	// --no-ext-diff, --no-textconv and --no-show-signature stop the repo's
	// config from naming programs for git to run while it builds the patches.
	out, err := git(root, "log", "--no-color", "--date=short", format,
		"--no-ext-diff", "--no-textconv", "--no-show-signature",
		"-L", fmt.Sprintf("%d,%d:%s", start, end, file))
	if err != nil {
		return nil, err
	}
	return parse(out), nil
}

// Dirty reports whether file has uncommitted changes, which make Log's line
// range unreliable.
func Dirty(root, file string) bool {
	out, err := git(root, "status", "--porcelain", "--", file)
	return err == nil && strings.TrimSpace(out) != ""
}

// commitStart matches the start of a commit header: the separator followed by
// a full hash (SHA-1 or SHA-256). Requiring the hash means a separator byte
// inside a crafted author or subject can't start a fake commit.
var commitStart = regexp.MustCompile("\x1e[0-9a-f]{40}(?:[0-9a-f]{24})?\x1f")

// parse splits `git log -L` output into commits. Each commit is a header
// line in our format, then its patch. Text from the repository is cleaned of
// terminal control characters (see safetext).
func parse(out string) []Commit {
	var commits []Commit
	starts := commitStart.FindAllStringIndex(out, -1)
	for i, s := range starts {
		end := len(out)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		header, patch, _ := strings.Cut(out[s[0]+1:end], "\n")
		f := strings.SplitN(header, "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		commits = append(commits, Commit{
			Hash:    f[0],
			Author:  safetext.String(f[1]),
			Date:    safetext.String(f[2]),
			Subject: safetext.String(f[3]),
			Patch:   safetext.String(strings.TrimSpace(patch)),
		})
	}
	return commits
}

// git runs a git command in dir and returns stdout. The two situations a
// user will commonly hit map to sentinel errors; anything else carries git's
// own message, minus the "fatal: " prefix.
//
// The repository may be untrusted, and its .git/config can name commands for
// git to run. safeConfig overrides the ones our commands would trigger.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append(append(safeConfig(), "-C", dir), args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		switch {
		case strings.Contains(msg, "not a git repository"):
			return "", ErrNotRepo
		case strings.Contains(msg, "There is no path"): // git log -L on a file not in HEAD
			return "", ErrNotCommitted
		}
		if msg == "" {
			return "", err // git not installed, or killed
		}
		return "", errors.New(strings.TrimPrefix(msg, "fatal: "))
	}
	return stdout.String(), nil
}

// safeConfig returns -c overrides, which beat the repository's own config:
//   - core.fsmonitor: `git status` would otherwise run the command it names.
//   - core.hooksPath: no repo hooks (e.g. post-index-change on an index refresh).
//   - safe.bareRepository: don't treat a bare-repo-shaped folder committed
//     inside the project as a repository with its own config.
func safeConfig() []string {
	return []string{
		"-c", "core.fsmonitor=false",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "safe.bareRepository=explicit",
	}
}
