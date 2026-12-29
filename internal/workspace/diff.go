// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
	"os"
	"strings"
)

// DiffInfo holds the commits, the diffstat and the diff of a repository since a
// base revision.
type DiffInfo struct {
	Commits []CommitInfo
	// Stat is the output of git diff --stat.
	Stat string
	Diff string
}

// CommitInfo describes a commit listed by [parseCommits].
type CommitInfo struct {
	Hash    string
	Message string
}

// Changes returns the commits, the stat and the diff of the repository in dir
// since base. An empty base means the root commit. It reads the commits from
// a mirror of dir and runs no git inside dir but the fetch.
func Changes(dir, base string) (*DiffInfo, error) {
	repo, head, err := mirror(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(repo) }()
	base, err = baseOrRoot(repo, base, head)
	if err != nil {
		return nil, fmt.Errorf("root: %w", err)
	}
	logOut, err := gitOutput("-C", repo, "log", "--oneline", base+".."+head)
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	stat, err := gitOutput("-C", repo, "diff", "--no-ext-diff", "--no-textconv", "--stat", base, head)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	diff, err := gitOutput("-C", repo, "diff", "--no-ext-diff", "--no-textconv", base, head)
	if err != nil {
		return nil, err
	}
	return &DiffInfo{
		Commits: parseCommits(logOut),
		Stat:    stat,
		Diff:    diff,
	}, nil
}

// parseCommits returns the commits listed in the output of git log --oneline.
func parseCommits(log string) []CommitInfo {
	if log == "" {
		return nil
	}
	var commits []CommitInfo
	for line := range strings.SplitSeq(log, "\n") {
		hash, msg, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		commits = append(commits, CommitInfo{Hash: hash, Message: msg})
	}
	return commits
}
