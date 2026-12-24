package ccr

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

type sessionEntry struct {
	id string
	// timestamp is the last "timestamp" found in the session's jsonl file,
	// falling back to the file's mtime when the jsonl has none.
	timestamp time.Time
	cwd       string
	pid       int // 0 if no live claude process is running this session
	// tokens is the session's cumulative token usage: input + output +
	// cache tokens summed across every assistant message.
	tokens int
	// configDir is the Claude Code config directory (CLAUDE_CONFIG_DIR)
	// the session file was found under; claude is resumed with it.
	configDir string
	// file is what the listing read from the session's jsonl. Its zero
	// value, for a session that did not come from a listing, has the file
	// looked up and read when it is needed.
	file listedFile
}

// listedFile is a session file as the listing found and read it, so the
// preview can show it without searching for the file and reading it again.
type listedFile struct {
	path  string
	size  int64
	mtime time.Time
	// info is what parseSessionInfo read; nil if it failed, so the preview
	// reads the file again and reports why.
	info *sessionInfo
}

// cwdGone reports whether the directory the session ran in no longer exists.
func (e sessionEntry) cwdGone() bool {
	return e.cwd != "" && !dirExists(e.cwd)
}

// sessionFile returns where the session's jsonl is: where the listing
// found it, or else wherever lookupSessionFile finds it now.
func (e sessionEntry) sessionFile() (string, error) {
	if e.file.path != "" {
		return e.file.path, nil
	}
	return lookupSessionFile(e.id)
}

// sessionInfoAt returns what parseSessionInfo reads from path, reusing what
// the listing read when it was this same file, unchanged since: size is
// the file's size now and mtime its modification time.
func (e sessionEntry) sessionInfoAt(path string, size int64, mtime time.Time) (sessionInfo, error) {
	f := e.file
	if f.info != nil && f.path == path && f.size == size && f.mtime.Equal(mtime) {
		return *f.info, nil
	}
	return parseSessionInfo(path)
}

// collectSessions walks ${CLAUDE_CONFIG_DIR}/projects/<dir>/<session_id>.jsonl
// and returns one entry per session file found across every project directory.
func collectSessions(root string) ([]sessionEntry, error) {
	projectDirs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	var entries []sessionEntry
	for _, pd := range projectDirs {
		if !pd.IsDir() {
			continue
		}
		sub, err := collectSessionsInDir(filepath.Join(root, pd.Name()))
		if err != nil {
			continue
		}
		entries = append(entries, sub...)
	}
	return entries, nil
}

// attachRunningPIDs sets pid on every entry whose id has a matching live
// claude process in pids (sessionID -> pid, as returned by
// loadRunningSessionPIDs).
func attachRunningPIDs(entries []sessionEntry, pids map[string]int) []sessionEntry {
	for i := range entries {
		entries[i].pid = pids[entries[i].id]
	}
	return entries
}

// collectSessionsInDir returns one entry per <session_id>.jsonl file found
// directly inside dir.
func collectSessionsInDir(dir string) ([]sessionEntry, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var entries []sessionEntry
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(dir, f.Name())
		parsed, err := parseSessionInfo(path)
		file := listedFile{path: path, size: info.Size(), mtime: info.ModTime()}
		if err == nil {
			file.info = &parsed
		}
		timestamp := parsed.endTime
		if timestamp.IsZero() {
			timestamp = info.ModTime()
		}
		entries = append(entries, sessionEntry{
			id:        strings.TrimSuffix(f.Name(), ".jsonl"),
			timestamp: timestamp,
			cwd:       parsed.cwd,
			tokens:    parsed.usage.total(),
			file:      file,
		})
	}
	return entries, nil
}
