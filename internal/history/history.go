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
	"os/exec"
	"strings"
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

// Separators that can't appear in commit metadata: \x1e starts a commit,
// \x1f separates its fields.
const format = "--format=\x1e%H\x1f%an\x1f%ad\x1f%s"

// Log returns the commits that changed lines start..end (1-based, inclusive)
// of file, newest first; the last one introduced the function. file is
// relative to root, which must be inside a git work tree.
//
// Line numbers are interpreted in the committed (HEAD) version of the file.
// If the file has uncommitted edits above the function the range is shifted;
// check Dirty and warn.
func Log(root, file string, start, end int) ([]Commit, error) {
	out, err := git(root, "log", "--no-color", "--date=short", format,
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

// parse splits `git log -L` output into commits. Each commit is a header
// line in our format, then its patch.
func parse(out string) []Commit {
	var commits []Commit
	for _, chunk := range strings.Split(out, "\x1e")[1:] {
		header, patch, _ := strings.Cut(chunk, "\n")
		f := strings.SplitN(header, "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		commits = append(commits, Commit{
			Hash:    f[0],
			Author:  f[1],
			Date:    f[2],
			Subject: f[3],
			Patch:   strings.TrimSpace(patch),
		})
	}
	return commits
}

// git runs a git command in dir and returns stdout. The two situations a
// user will commonly hit map to sentinel errors; anything else carries git's
// own message, minus the "fatal: " prefix.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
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
