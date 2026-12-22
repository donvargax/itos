package release

import "strings"

// Commit is what says whether a commit releases: its message and the files it
// changes, by their paths from the repository's root.
type Commit struct {
	Message string
	Files   []string
}

// Releases says whether the release cut counts the commit: Releasable by its
// message, or a build changing the root go.mod or go.sum, since they pick the
// Go toolchain and the modules of the binary users install (issue 328).
func (c Commit) Releases() bool {
	if Releasable(c.Message) {
		return true
	}
	if Type(c.Message) != "build" {
		return false
	}
	for _, f := range c.Files {
		if f == "go.mod" || f == "go.sum" {
			return true
		}
	}
	return false
}

// LogArgs are git's arguments for the log of rng that Commits reads. git lists
// no files for a merge (--diff-merges=off), so a change is its own commit's.
func LogArgs(rng string) []string {
	return []string{"log", "--format=%x1e%B%x1f", "--name-only", "--no-renames", "--diff-merges=off", rng}
}

// Commits reads what git printed for LogArgs.
func Commits(log string) []Commit {
	var out []Commit
	for _, record := range strings.Split(log, "\x1e") {
		message, files, ok := strings.Cut(record, "\x1f")
		if !ok {
			continue
		}
		// A path a line, spaces and all; git quotes one holding a newline.
		names := strings.FieldsFunc(files, func(r rune) bool { return r == '\n' })
		out = append(out, Commit{Message: strings.TrimSpace(message), Files: names})
	}
	return out
}
