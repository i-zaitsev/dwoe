// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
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
// since base. An empty base means the root commit.
func Changes(dir, base string) (*DiffInfo, error) {
	base, err := baseOrRoot(dir, base)
	if err != nil {
		return nil, fmt.Errorf("root: %w", err)
	}
	logOut, err := wsGit(dir, "log", "--oneline", base+"..HEAD")
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	stat, err := wsGit(dir, "diff", "--no-ext-diff", "--no-textconv", "--stat", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	diff, err := wsGit(dir, "diff", "--no-ext-diff", "--no-textconv", base, "HEAD")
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
