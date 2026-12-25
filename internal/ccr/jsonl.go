package ccr

import (
	"os"
	"path/filepath"
	"strings"
)

// Record represents a single line of a Claude Code session JSONL file.
type Record struct {
	Type       string         `json:"type"`
	Cwd        string         `json:"cwd,omitempty"`
	LastPrompt string         `json:"lastPrompt,omitempty"`
	AiTitle    string         `json:"aiTitle,omitempty"`
	Timestamp  string         `json:"timestamp,omitempty"`
	Message    *recordMessage `json:"message,omitempty"`
}

// recordMessage holds the parts of an assistant "message" object needed to
// tally token usage: its id (to de-duplicate lines that repeat the same
// message, e.g. one per content block) and its usage counts.
type recordMessage struct {
	ID    string       `json:"id,omitempty"`
	Usage *recordUsage `json:"usage,omitempty"`
}

// recordUsage mirrors the token counts on an assistant message's
// "usage" object.
type recordUsage struct {
	InputTokens              int `json:"input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	OutputTokens             int `json:"output_tokens"`
}

// tokenUsage is a session's cumulative token usage, kept split by kind so
// the preview pane can show the breakdown behind the total.
type tokenUsage struct {
	input         int
	output        int
	cacheCreation int
	cacheRead     int
}

// total returns the sum of every kind of token in u.
func (u tokenUsage) total() int {
	return u.input + u.output + u.cacheCreation + u.cacheRead
}

// addTokens folds rec's usage into u when rec is an assistant message
// carrying usage, skipping it if its message id has already been seen
// (session JSONL files repeat the same message, and its usage, once per
// content block).
func addTokens(seen map[string]bool, rec Record, u *tokenUsage) {
	if rec.Type != "assistant" || rec.Message == nil || rec.Message.Usage == nil {
		return
	}
	if id := rec.Message.ID; id != "" {
		if seen[id] {
			return
		}
		seen[id] = true
	}
	usage := rec.Message.Usage
	u.input += usage.InputTokens
	u.output += usage.OutputTokens
	u.cacheCreation += usage.CacheCreationInputTokens
	u.cacheRead += usage.CacheReadInputTokens
}

// configDir returns CLAUDE_CONFIG_DIR if set, otherwise ${HOME}/.claude.
func configDir() string {
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".claude"
	}
	return filepath.Join(home, ".claude")
}

// encodeProjectDir converts a working directory path into the directory
// name Claude Code uses for it under ${CLAUDE_CONFIG_DIR}/projects: every
// character outside a-zA-Z0-9 becomes '-' (one per character, however many
// bytes it takes).
func encodeProjectDir(path string) string {
	var b strings.Builder
	b.Grow(len(path))
	for _, r := range path {
		if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// cwdChooser picks, from the "cwd" fields of a session file's lines, the
// directory the session belongs to: the last one that encodes to the name of
// the project directory the file sits in. When none does, it is the existing
// directory that name stands for (see findProjectCwd), and failing that the
// first one. A session moved to another folder (see relocateSession) keeps
// its old lines, whose cwd is the folder it left, and has no others until
// claude writes one in the new folder, so the first cwd alone would point
// back there; the project directory is what claude --resume
// finds the session by, so the cwd matching it is where to resume. A session
// that never moved has its original cwd matching, and a later line whose cwd
// wandered elsewhere does not.
type cwdChooser struct {
	project string
	first   string
	matched string
	last    string // the cwd checked last, to skip re-encoding repeats
}

func newCwdChooser(path string) cwdChooser {
	return cwdChooser{project: filepath.Base(filepath.Dir(path))}
}

func (c *cwdChooser) add(cwd string) {
	if cwd == "" || cwd == c.last {
		return
	}
	c.last = cwd
	if c.first == "" {
		c.first = cwd
	}
	if encodeProjectDir(cwd) == c.project {
		c.matched = cwd
	}
}

func (c cwdChooser) cwd() string {
	if c.matched != "" {
		return c.matched
	}
	if c.first != "" {
		if dir := findProjectCwd(c.project); dir != "" {
			return dir
		}
	}
	return c.first
}

// findProjectCwd returns an existing directory that encodes to project, or
// "" if there is none. Different directories can encode the same (/a/b-c and
// /a/b/c), and nothing tells which one was meant, but the session is claude's
// in any of them; ccr's own directory is preferred, as that is where its
// sessions are being asked for.
func findProjectCwd(project string) string {
	if !strings.HasPrefix(project, "-") { // not an absolute path
		return ""
	}
	if wd, err := os.Getwd(); err == nil && encodeProjectDir(wd) == project {
		return wd
	}
	return findEncodedDir(string(filepath.Separator), project)
}

// findEncodedDir looks under dir, which ends in a separator, for a directory
// whose path from that separator on encodes to rest. Only directories whose
// name rest continues with are gone into.
func findEncodedDir(dir, rest string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		// symlinks are not followed: claude uses the physical path
		if !e.IsDir() {
			continue
		}
		left, ok := strings.CutPrefix(rest, "-"+encodeProjectDir(e.Name()))
		if !ok {
			continue
		}
		path := dir + e.Name()
		if left == "" {
			return path
		}
		if strings.HasPrefix(left, "-") {
			if found := findEncodedDir(path+string(filepath.Separator), left); found != "" {
				return found
			}
		}
	}
	return ""
}
