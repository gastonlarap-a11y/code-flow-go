package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LastFetch is when a repository last heard from a remote (GIT-056).
type LastFetch struct {
	// At is an RFC 3339 time in UTC, or nil when the repository has no record of ever having
	// heard from one.
	At *string `json:"at"`
}

// LastFetched answers when repo last heard from a remote: the moment of its last fetch (a pull is
// one), or — for a clone that has not fetched since — the moment it was cloned.
//
// What the graph shows of a remote is what the last fetch brought, so this is how old that picture
// is. Git keeps no such date as data: the last fetch is the modification time of `FETCH_HEAD`,
// which every fetch rewrites, and the clone is the reflog's first entry for as long as the reflog
// keeps it. A repository with neither — one made with `git init`, or a clone older than its
// reflog — answers nil.
func LastFetched(ctx context.Context, repo string) (LastFetch, error) {
	runner := NewRunner(repo)

	// Asked of git rather than assumed to be `.git/FETCH_HEAD`: a worktree has its own.
	located, err := runner.Run(ctx, "rev-parse", "--git-path", "FETCH_HEAD")
	if err != nil {
		return LastFetch{}, err
	}
	if located.Failed() {
		return LastFetch{}, fmt.Errorf("git rev-parse failed: %s", located.Detail())
	}
	path := strings.TrimSpace(located.Stdout)
	if !filepath.IsAbs(path) {
		path = filepath.Join(repo, path)
	}
	if info, statErr := os.Stat(path); statErr == nil {
		return lastFetchAt(info.ModTime()), nil
	}

	// No fetch yet. `%gs` is the reflog's own account of each entry and `%gd` with a unix date its
	// moment: `HEAD@{1764809581}`.
	reflog, err := runner.Run(ctx, "log", "-g", "--date=unix", "--format=%gd%x09%gs", "HEAD")
	if err != nil {
		return LastFetch{}, err
	}
	if reflog.Failed() {
		// A repository with no commit has no reflog to read: nothing was ever heard.
		return LastFetch{}, nil
	}
	for line := range strings.SplitSeq(reflog.Stdout, "\n") {
		selector, subject, found := strings.Cut(line, "\t")
		if !found || !strings.HasPrefix(subject, "clone: ") {
			continue
		}
		open, shut := strings.Index(selector, "@{"), strings.LastIndex(selector, "}")
		if open < 0 || shut < open {
			continue
		}
		seconds, parseErr := strconv.ParseInt(selector[open+2:shut], 10, 64)
		if parseErr != nil {
			continue
		}
		return lastFetchAt(time.Unix(seconds, 0)), nil
	}
	return LastFetch{}, nil
}

func lastFetchAt(moment time.Time) LastFetch {
	at := moment.UTC().Format(time.RFC3339)
	return LastFetch{At: &at}
}
