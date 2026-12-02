package ccr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

func TestPreviewViewServingURLAfterEnded(t *testing.T) {
	end := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := previewView(previewData{
		sessionID:  "session-x",
		cwd:        "/tmp/proj",
		size:       123,
		end:        end,
		servingURL: "http://localhost:8000/abc",
	}, 20, 100)

	lines := strings.Split(got, "\n")
	endIdx, servingIdx := -1, -1
	for i, l := range lines {
		if strings.HasPrefix(l, "Ended:") {
			endIdx = i
		}
		if strings.HasPrefix(l, "Serving at:") {
			servingIdx = i
		}
	}
	if endIdx == -1 {
		t.Fatalf("no Ended: line found in %q", got)
	}
	if servingIdx != endIdx+1 {
		t.Errorf("Serving at: line at %d, want immediately after Ended: at %d\noutput:\n%s", servingIdx, endIdx, got)
	}
	if !strings.Contains(got, "Serving at: http://localhost:8000/abc") {
		t.Errorf("expected exact URL in output: %s", got)
	}
}

func TestPreviewViewNoServingURL(t *testing.T) {
	got := previewView(previewData{sessionID: "session-x", cwd: "/tmp/proj", size: 123}, 20, 100)
	if strings.Contains(got, "Serving at:") {
		t.Errorf("did not expect a Serving at: line when servingURL is empty: %s", got)
	}
}

func TestPreviewViewConfigDir(t *testing.T) {
	got := previewView(previewData{sessionID: "session-x", cwd: "/tmp/proj", configDir: "/home/u/.claude-work"}, 20, 100)
	lines := strings.Split(got, "\n")
	if len(lines) < 3 || lines[2] != "Config: /home/u/.claude-work" {
		t.Errorf("want a Config: line right after Directory:, got %q", got)
	}
	if got := previewView(previewData{sessionID: "session-x", cwd: "/tmp/proj"}, 20, 100); strings.Contains(got, "Config:") {
		t.Errorf("did not expect a Config: line without configDir: %s", got)
	}
}

func TestLoadPreviewShowsConfigDirOnlyWhenAsked(t *testing.T) {
	setupPreviewFixture(t, "session-a", "/tmp/proj-a")

	m := newPickerModel([]sessionEntry{{id: "session-a", configDir: "/cfg"}})
	if m.preview.configDir != "" {
		t.Errorf("configDir = %q, want it hidden with a single config dir", m.preview.configDir)
	}
	m.showConfigDir = true
	m.preview.sessionID = "" // force a re-read
	m.loadPreview()
	if m.preview.configDir != "/cfg" {
		t.Errorf("configDir = %q, want /cfg", m.preview.configDir)
	}
}

func TestPreviewViewError(t *testing.T) {
	got := previewView(previewData{sessionID: "session-x", err: errors.New("boom")}, 20, 40)
	if !strings.HasPrefix(got, "error: ") {
		t.Errorf("previewView(err) = %q, want it to start with \"error: \"", got)
	}
}

func TestPreviewViewWithAiTitleAndStart(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got := previewView(previewData{
		sessionID: "session-x",
		cwd:       "/tmp/proj",
		size:      100,
		aiTitle:   "My Title",
		start:     start,
	}, 20, 100)
	if !strings.Contains(got, "Title: My Title") {
		t.Errorf("previewView = %q, want Title: My Title", got)
	}
	if !strings.Contains(got, "Started:") {
		t.Errorf("previewView = %q, want Started: line", got)
	}
	if strings.Contains(got, "Ended:") {
		t.Errorf("previewView = %q, did not expect Ended: line for zero end time", got)
	}
}

func TestPreviewViewWithPromptsWraps(t *testing.T) {
	prompts := []string{"first prompt", "a much longer second prompt that needs wrapping across lines"}
	got := previewView(previewData{sessionID: "session-x", cwd: "/tmp/proj", size: 10, prompts: prompts}, 40, 20)
	if !strings.Contains(got, "Prompts:") {
		t.Errorf("previewView = %q, want a Prompts: section", got)
	}
	if !strings.Contains(got, "·first prompt") {
		t.Errorf("previewView = %q, want the first prompt bulleted", got)
	}
	lineCount := strings.Count(got, "\n") + 1
	if lineCount > 40 {
		t.Errorf("previewView produced %d lines, want at most the height budget (40)", lineCount)
	}
}

func TestPreviewViewHeightTruncation(t *testing.T) {
	prompts := []string{"p1", "p2", "p3"}
	got := previewView(previewData{
		sessionID: "session-x",
		cwd:       "/tmp/proj",
		size:      10,
		aiTitle:   "title",
		prompts:   prompts,
	}, 3, 40)
	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Errorf("previewView height-truncated output has %d lines, want 3: %q", len(lines), got)
	}
}

func TestTruncate(t *testing.T) {
	long := strings.Repeat("日本語のテキスト and ascii ", 20000) // ~0.5MB, like a jsonl line
	for _, c := range []struct {
		in    string
		width int
		want  string
	}{
		{"hello", 0, "hello"}, // no width to fit: left alone
		{"hi", 10, "hi"},
		{"hello world", 5, "hell…"},
		{"日本語", 5, "日本…"}, // wide characters count as two columns
		{long, 12, "日本語のテ…"},
	} {
		if got := truncate(c.in, c.width); got != c.want {
			t.Errorf("truncate(%.20q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}

	// a long string is cut from a prefix rather than measured whole, which
	// must not change the result, including where the prefix alone fits
	for _, in := range []string{
		long,
		"ab" + strings.Repeat("\u200b", 300) + "cdef", // zero width, past the prefix
		strings.Repeat("x", 5000) + "日本",
	} {
		for _, width := range []int{1, 4, 80, 300} {
			if got, want := truncate(in, width), runewidth.Truncate(in, width, "…"); got != want {
				t.Errorf("truncate(%.20q, %d) = %.40q, want %.40q as runewidth cuts it", in, width, got, want)
			}
		}
	}
}

func TestViewProducesListAndPreview(t *testing.T) {
	cwd := t.TempDir() // an existing directory, so the preview has nothing to flag
	setupPreviewFixture(t, "session-a", cwd)
	m := newPickerModel([]sessionEntry{{id: "session-a"}})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = updated.(pickerModel)

	got := ansi.Strip(m.View().Content)
	if !strings.Contains(got, "SESSION ID") {
		t.Errorf("View() = %q, want the list header", got)
	}
	if !strings.Contains(got, "Directory: "+cwd) {
		t.Errorf("View() = %q, want the preview pane", got)
	}
}

func TestHumanSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
	}
	for _, c := range cases {
		if got := humanSize(c.in); got != c.want {
			t.Errorf("humanSize(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestHumanCount(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1.0K"},
		{1500, "1.5K"},
		{1000000, "1.0M"},
		// just below a unit boundary: %.1f rounds up, so these must roll
		// over to the next unit instead of printing "1000.0K"
		{999999, "1.0M"},
		{999999999, "1.0G"},
	}
	for _, c := range cases {
		if got := humanCount(c.in); got != c.want {
			t.Errorf("humanCount(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPreviewViewShowsTokenBreakdown(t *testing.T) {
	p := previewData{
		sessionID: "session-x",
		cwd:       "/tmp/proj",
		size:      123,
		tokens:    tokenUsage{input: 1200, output: 3400, cacheCreation: 56000, cacheRead: 780000},
	}
	got := previewView(p, 20, 200)

	want := "Tokens: 840.6K (in 1.2K / out 3.4K / cache write 56.0K / cache read 780.0K)"
	if !strings.Contains(got, want) {
		t.Errorf("previewView = %q, want a line containing %q", got, want)
	}
	// the whole line has to survive an 80-column terminal uncut
	narrow := previewView(p, 20, 80)
	if !strings.Contains(narrow, want) {
		t.Errorf("previewView(width=80) = %q, want the token line to fit uncut", narrow)
	}
}

func TestViewShowsFullSessionIDWhenListShortensIt(t *testing.T) {
	id := "0123abcd-4567-89ef-0123-456789abcdef"
	setupPreviewFixture(t, id, "/tmp/proj-a")

	m := newPickerModel([]sessionEntry{{id: id}})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	m = updated.(pickerModel)

	got := ansi.Strip(m.View().Content)
	if !strings.Contains(got, "Session: "+id) {
		t.Errorf("View() = %q, want the preview to carry the full session id", got)
	}
}

func TestListViewShowsTokensColumn(t *testing.T) {
	sessions := []sessionEntry{{id: "abc", tokens: 1500}}
	got := ansi.Strip(listView(sessions, 0, 10, 100))

	if !strings.Contains(got, "TOKENS") {
		t.Errorf("listView header = %q, want a TOKENS column", got)
	}
	if !strings.Contains(got, "1.5K") {
		t.Errorf("listView = %q, want the session's token count formatted as 1.5K", got)
	}
}

func TestListIDWidthShortensOnNarrowTerminals(t *testing.T) {
	wide := rowPrefixWidth(fullIDWidth) + minCwdWidth
	if got := listIDWidth(wide); got != fullIDWidth {
		t.Errorf("listIDWidth(%d) = %d, want the full id width %d", wide, got, fullIDWidth)
	}
	if got := listIDWidth(wide - 1); got != shortIDWidth {
		t.Errorf("listIDWidth(%d) = %d, want the short id width %d", wide-1, got, shortIDWidth)
	}
	if got := listIDWidth(80); got != shortIDWidth {
		t.Errorf("listIDWidth(80) = %d, want the short id width %d", got, shortIDWidth)
	}
}

func TestListViewKeepsCwdVisibleOnNarrowTerminal(t *testing.T) {
	id := "0123abcd-4567-89ef-0123-456789abcdef"
	sessions := []sessionEntry{{id: id, cwd: "/home/me/projects/my-project", tokens: 1500}}

	narrow := ansi.Strip(listView(sessions, 0, 10, 80))
	if strings.Contains(narrow, id) {
		t.Errorf("listView(80) = %q, want the session id shortened", narrow)
	}
	if !strings.Contains(narrow, id[:shortIDWidth]) {
		t.Errorf("listView(80) = %q, want the id's first %d characters", narrow, shortIDWidth)
	}
	if !strings.Contains(narrow, "my-project") {
		t.Errorf("listView(80) = %q, want the full CWD basename to still fit", narrow)
	}
	if !strings.Contains(narrow, "ID") {
		t.Errorf("listView(80) = %q, want a shortened id header", narrow)
	}

	wide := ansi.Strip(listView(sessions, 0, 10, 120))
	if !strings.Contains(wide, id) {
		t.Errorf("listView(120) = %q, want the full session id", wide)
	}
	if !strings.Contains(wide, "SESSION ID") {
		t.Errorf("listView(120) = %q, want the full id header", wide)
	}
	if !strings.Contains(wide, "my-project") {
		t.Errorf("listView(120) = %q, want the CWD basename", wide)
	}
}

func TestWrapNonPositiveWidthReturnsUnsplit(t *testing.T) {
	got := wrap("hello world", 0)
	if len(got) != 1 || got[0] != "hello world" {
		t.Errorf("wrap(width<=0) = %v, want unsplit input", got)
	}
}

func TestWrapSplitsLongLine(t *testing.T) {
	got := wrap("hello world foo bar", 8)
	if len(got) < 2 {
		t.Fatalf("wrap = %v, want multiple lines", got)
	}
	for _, l := range got {
		if len(l) > 8 {
			t.Errorf("line %q exceeds width 8", l)
		}
	}
}

func TestUpdateCursorMovement(t *testing.T) {
	m := pickerModel{sessions: []sessionEntry{{id: "a"}, {id: "b"}, {id: "c"}}}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	pm := updated.(pickerModel)
	if pm.cursor != 1 {
		t.Fatalf("cursor after down = %d, want 1", pm.cursor)
	}

	updated, _ = pm.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	pm = updated.(pickerModel)
	if pm.cursor != 0 {
		t.Fatalf("cursor after up = %d, want 0", pm.cursor)
	}

	// up at the top stays at 0
	updated, _ = pm.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	pm = updated.(pickerModel)
	if pm.cursor != 0 {
		t.Errorf("cursor after up at top = %d, want 0", pm.cursor)
	}

	// down past the bottom stays at len-1
	for i := 0; i < 5; i++ {
		updated, _ = pm.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		pm = updated.(pickerModel)
	}
	if pm.cursor != 2 {
		t.Errorf("cursor after repeated down = %d, want 2 (clamped)", pm.cursor)
	}
}

func TestUpdateEnterSelectsAndQuits(t *testing.T) {
	m := pickerModel{sessions: []sessionEntry{{id: "a"}, {id: "b"}}, cursor: 1}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pm := updated.(pickerModel)
	if pm.selected.id != "b" {
		t.Errorf("selected.id = %q, want %q", pm.selected.id, "b")
	}
	if cmd == nil {
		t.Fatal("expected a quit command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("cmd() = %T, want tea.QuitMsg", cmd())
	}
}

func TestUpdateQuitKeys(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{
		{Code: 'c', Mod: tea.ModCtrl},
		{Code: tea.KeyEsc},
		{Code: 'q'},
	} {
		m := pickerModel{sessions: []sessionEntry{{id: "a"}}}
		_, cmd := m.Update(key)
		if cmd == nil {
			t.Fatalf("key %q: expected a quit command", key.String())
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("key %q: cmd() = %T, want tea.QuitMsg", key.String(), cmd())
		}
	}
}

func TestResetPreviewClearsState(t *testing.T) {
	m := pickerModel{preview: previewData{
		sessionID: "session-x", cwd: "/tmp/x", size: 42, aiTitle: "t",
		prompts: []string{"p"}, start: time.Now(), end: time.Now(),
		tokens: tokenUsage{input: 1}, servingURL: "http://localhost:8000/session-x",
	}}
	m.resetPreview(nil)

	if m.preview.cwd != "" || m.preview.size != 0 || m.preview.aiTitle != "" || m.preview.prompts != nil {
		t.Errorf("resetPreview did not clear preview fields: %+v", m.preview)
	}
	if !m.preview.start.IsZero() || !m.preview.end.IsZero() {
		t.Errorf("resetPreview did not clear start/end times: %+v", m.preview)
	}
	if m.preview.tokens != (tokenUsage{}) {
		t.Errorf("resetPreview did not clear token usage: %+v", m.preview)
	}
	// the id and serving URL describe the session itself, not what was read
	// out of it, so they survive
	if m.preview.sessionID != "session-x" {
		t.Errorf("resetPreview cleared sessionID: %+v", m.preview)
	}
	if m.preview.servingURL != "http://localhost:8000/session-x" {
		t.Errorf("resetPreview cleared servingURL: %+v", m.preview)
	}
}

// setupPreviewFixture creates a fake ${CLAUDE_CONFIG_DIR}/projects/.../<id>.jsonl
// so loadPreview (via findSessionFile/parseSessionInfo) can resolve it.
func setupPreviewFixture(t *testing.T, sessionID, cwd string) {
	t.Helper()
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	projDir := filepath.Join(configDir, "projects", encodeProjectDir(cwd))
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"type":"user","cwd":"` + cwd + `","timestamp":"2026-01-01T00:00:00Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(projDir, sessionID+".jsonl"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNewPickerModelLoadsInitialPreview(t *testing.T) {
	setupPreviewFixture(t, "session-a", "/tmp/proj-a")

	m := newPickerModel([]sessionEntry{{id: "session-a"}})
	if m.preview.cwd != "/tmp/proj-a" {
		t.Errorf("previewCwd = %q, want /tmp/proj-a", m.preview.cwd)
	}
	if m.preview.err != nil {
		t.Errorf("previewErr = %v, want nil", m.preview.err)
	}
}

func TestLoadPreviewUpdatesOnCursorMove(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	for id, cwd := range map[string]string{"session-a": "/tmp/proj-a", "session-b": "/tmp/proj-b"} {
		projDir := filepath.Join(configDir, "projects", encodeProjectDir(cwd))
		if err := os.MkdirAll(projDir, 0o755); err != nil {
			t.Fatal(err)
		}
		content := `{"type":"user","cwd":"` + cwd + `","timestamp":"2026-01-01T00:00:00Z"}` + "\n"
		if err := os.WriteFile(filepath.Join(projDir, id+".jsonl"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	m := newPickerModel([]sessionEntry{{id: "session-a"}, {id: "session-b"}})
	if m.preview.cwd != "/tmp/proj-a" {
		t.Fatalf("initial previewCwd = %q, want /tmp/proj-a", m.preview.cwd)
	}

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	pm := updated.(pickerModel)
	if pm.preview.cwd != "/tmp/proj-b" {
		t.Errorf("previewCwd after moving cursor = %q, want /tmp/proj-b", pm.preview.cwd)
	}
}

func TestLoadPreviewMissingSessionFileSetsErr(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if err := os.MkdirAll(filepath.Join(configDir, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := newPickerModel([]sessionEntry{{id: "does-not-exist"}})
	if m.preview.err == nil {
		t.Error("expected previewErr to be set for a missing session file")
	}
}

func TestListViewKeyLegendIsLastLine(t *testing.T) {
	sessions := []sessionEntry{{id: "abc"}, {id: "def"}}
	got := listView(sessions, 0, 10, 100)

	lines := strings.Split(got, "\n")
	if len(lines) != 10 {
		t.Fatalf("got %d lines, want 10 (height budget): %q", len(lines), got)
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, "move") || !strings.Contains(last, "quit") {
		t.Errorf("last line = %q, want it to contain the key legend", last)
	}
}

func TestPickerOpensAndClosesTheJSONLViewer(t *testing.T) {
	setupPreviewFixture(t, "session-a", "/tmp/proj-a")
	m := newPickerModel([]sessionEntry{{id: "session-a"}})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(pickerModel)

	updated, _ = m.Update(tea.KeyPressMsg{Code: 'i'})
	m = updated.(pickerModel)
	if m.viewer == nil {
		t.Fatal("i did not open the jsonl viewer")
	}
	got := ansi.Strip(m.View().Content)
	if !strings.Contains(got, "LINE") || strings.Contains(got, "SESSION ID") {
		t.Errorf("View() = %q, want the viewer instead of the picker", got)
	}

	// while it is open the picker's own keys are the viewer's
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'q'})
	m = updated.(pickerModel)
	if cmd != nil {
		t.Error("q inside the viewer should return to the picker, not quit ccr")
	}
	if m.viewer != nil {
		t.Error("q did not close the viewer")
	}
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "SESSION ID") {
		t.Errorf("View() = %q, want the picker back", got)
	}
}

func TestPickerJSONLViewerMissingSessionShowsStatus(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if err := os.MkdirAll(filepath.Join(configDir, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := pickerModel{sessions: []sessionEntry{{id: "does-not-exist"}}}
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'i'})
	pm := updated.(pickerModel)

	if pm.viewer != nil {
		t.Error("no viewer should open for a session that cannot be read")
	}
	if !strings.HasPrefix(pm.statusMsg, "error: ") {
		t.Errorf("statusMsg = %q, want the failure reported", pm.statusMsg)
	}
}

// With no browser to open — a server, or -n — v still has to leave the URL
// somewhere the reader can see and copy it.
func TestPickerVShowsURLWhenNoBrowserIsOpened(t *testing.T) {
	const id = "88888888-8888-8888-8888-888888888888"
	setupFixtureSession(t, id, "hello")

	t.Run("no opener on this machine", func(t *testing.T) {
		t.Setenv("BROWSER", "")
		withFallbackOpenerStub(t, nil)

		m := pickerModel{sessions: []sessionEntry{{id: id}}, width: 90, height: 30}
		updated, _ := m.Update(tea.KeyPressMsg{Code: 'v'})
		pm := updated.(pickerModel)

		if !strings.HasPrefix(pm.statusMsg, "serving at http://") {
			t.Errorf("statusMsg = %q, want the transcript URL", pm.statusMsg)
		}
		if !strings.HasSuffix(pm.preview.servingURL, "/"+id) {
			t.Errorf("preview.servingURL = %q, want the transcript URL", pm.preview.servingURL)
		}
	})

	t.Run("-n with an opener available", func(t *testing.T) {
		t.Setenv("BROWSER", "myopener")
		captured := withStartCommandStub(t)

		m := pickerModel{sessions: []sessionEntry{{id: id}}, width: 90, height: 30, noBrowser: true}
		updated, _ := m.Update(tea.KeyPressMsg{Code: 'v'})
		pm := updated.(pickerModel)

		if len(*captured) > 0 {
			t.Errorf("ran %v, want -n to leave the browser alone", *captured)
		}
		if !strings.HasPrefix(pm.statusMsg, "serving at http://") {
			t.Errorf("statusMsg = %q, want the transcript URL", pm.statusMsg)
		}
	})
}

// n and p step a line in the jsonl viewer, so the session list moves with
// them too rather than only with j and k.
func TestPickerStepsWithNAndP(t *testing.T) {
	sessions := []sessionEntry{{id: "a"}, {id: "b"}, {id: "c"}}
	m := pickerModel{sessions: sessions}

	step := func(m pickerModel, keys ...rune) pickerModel {
		for _, k := range keys {
			updated, _ := m.Update(tea.KeyPressMsg{Code: k})
			m = updated.(pickerModel)
		}
		return m
	}

	if got := step(m, 'n').cursor; got != 1 {
		t.Errorf("cursor after n = %d, want 1 (the same as j)", got)
	}
	if got := step(m, 'n', 'n', 'p').cursor; got != 1 {
		t.Errorf("cursor after n n p = %d, want 1 (p matching k)", got)
	}
	// they land exactly where j and k do
	if withNP, withJK := step(m, 'n', 'n', 'p'), step(m, 'j', 'j', 'k'); withNP.cursor != withJK.cursor {
		t.Errorf("n/p reached %d but j/k reached %d", withNP.cursor, withJK.cursor)
	}
	// and they stop at the ends
	if got := step(m, 'p').cursor; got != 0 {
		t.Errorf("p at the top = %d, want 0", got)
	}
	if got := step(m, 'n', 'n', 'n', 'n').cursor; got != 2 {
		t.Errorf("n past the bottom = %d, want it clamped to 2", got)
	}
}

func TestPickerPagingKeys(t *testing.T) {
	var sessions []sessionEntry
	for i := 0; i < 60; i++ {
		sessions = append(sessions, sessionEntry{id: fmt.Sprintf("s%02d", i)})
	}
	m := pickerModel{sessions: sessions, width: 90, height: 30}
	page := m.listRowCount()
	if page < 2 || page >= len(sessions) {
		t.Fatalf("listRowCount = %d, want a usable page for this fixture", page)
	}

	press := func(m pickerModel, keys ...string) pickerModel {
		for _, k := range keys {
			var msg tea.KeyPressMsg
			switch k {
			case "space":
				msg = tea.KeyPressMsg{Code: ' '}
			case "backspace":
				msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
			case "pgdown":
				msg = tea.KeyPressMsg{Code: tea.KeyPgDown}
			case "pgup":
				msg = tea.KeyPressMsg{Code: tea.KeyPgUp}
			default:
				msg = tea.KeyPressMsg{Code: rune(k[0])}
			}
			updated, _ := m.Update(msg)
			m = updated.(pickerModel)
		}
		return m
	}

	if got := press(m, "space").cursor; got != page {
		t.Errorf("cursor after space = %d, want one page down (%d)", got, page)
	}
	if got := press(m, "space", "b").cursor; got != 0 {
		t.Errorf("cursor after space then b = %d, want back at the top", got)
	}
	if got := press(m, "space", "backspace").cursor; got != 0 {
		t.Errorf("cursor after space then backspace = %d, want back at the top", got)
	}

	// the PageDown/PageUp keys mean what they say, which they did not before
	if got := press(m, "pgdown").cursor; got != page {
		t.Errorf("cursor after PageDown = %d, want one page down (%d)", got, page)
	}
	if got := press(m, "pgdown", "pgup").cursor; got != 0 {
		t.Errorf("cursor after PageDown then PageUp = %d, want back at the top", got)
	}
	// and space/b stand in for exactly those keys
	if withSpace, withPgDown := press(m, "space").cursor, press(m, "pgdown").cursor; withSpace != withPgDown {
		t.Errorf("space reached %d but PageDown reached %d", withSpace, withPgDown)
	}

	// paging stops at the ends rather than running past them
	if got := press(m, "b").cursor; got != 0 {
		t.Errorf("paging up at the top = %d, want 0", got)
	}
	deep := press(m, "space", "space", "space", "space", "space", "space", "space", "space")
	if deep.cursor != len(sessions)-1 {
		t.Errorf("paging past the bottom = %d, want it clamped to %d", deep.cursor, len(sessions)-1)
	}
}

// A page has to move by what the list is actually showing, so View and the
// paging keys have to agree on the split.
func TestListRowCountMatchesWhatTheListDraws(t *testing.T) {
	for _, height := range []int{10, 24, 30, 60} {
		m := pickerModel{sessions: []sessionEntry{{id: "a"}}, width: 90, height: height}
		listHeight, _ := m.paneHeights()
		drawn := strings.Count(listView(m.sessions, 0, listHeight, 90), "\n") + 1
		if drawn != listHeight {
			t.Errorf("height %d: the list drew %d lines but was given %d", height, drawn, listHeight)
		}
		// the rows a page moves are those lines less the header and legend
		if got, want := m.listRowCount(), listHeight-2; got != want && want > 0 {
			t.Errorf("height %d: listRowCount = %d, want %d", height, got, want)
		}
	}
}

func TestPickerFiltersToMatches(t *testing.T) {
	sessions := []sessionEntry{
		{id: "aaa", cwd: "/home/me/alpha"},
		{id: "bbb", cwd: "/home/me/bravo"},
		{id: "ccc", cwd: "/home/me/charlie"},
	}
	m := pickerModel{sessions: sessions, width: 90, height: 30}
	typed := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }
	press := func(m pickerModel, keys ...tea.KeyPressMsg) pickerModel {
		for _, k := range keys {
			updated, _ := m.Update(k)
			m = updated.(pickerModel)
		}
		return m
	}

	// typing narrows the list to what matches, by cwd as well as by id
	filtered := press(m, typed('/'), typed('c'), typed('h'))
	if got := len(filtered.rows()); got != 1 {
		t.Fatalf("%d sessions showing, want just the charlie one", got)
	}
	session, ok := filtered.current()
	if !ok || session.id != "ccc" {
		t.Errorf("cursor is on %+v, want the charlie session", session)
	}
	view := ansi.Strip(filtered.View().Content)
	if !strings.Contains(view, "charlie") || strings.Contains(view, "bravo") {
		t.Errorf("View() = %q, want only the matching session listed", view)
	}
	if !strings.Contains(view, "1/3") {
		t.Errorf("View() = %q, want the prompt to say how much is showing", view)
	}

	// enter keeps the filter and hands the keys back, so it does not also
	// resume on the keystroke that ends the typing
	applied := press(filtered, tea.KeyPressMsg{Code: tea.KeyEnter})
	if applied.search.typing || !applied.search.filtering() {
		t.Error("enter should stop the typing but keep the filter")
	}
	if applied.selected.id != "" {
		t.Error("the enter that ends the typing must not also resume a session")
	}
	// a second enter resumes, from the filtered list
	resumed := press(applied, tea.KeyPressMsg{Code: tea.KeyEnter})
	if resumed.selected.id != "ccc" {
		t.Errorf("selected = %q, want the session the filter left showing", resumed.selected.id)
	}

	// esc clears the filter rather than quitting
	cleared := press(applied, tea.KeyPressMsg{Code: tea.KeyEsc})
	if cleared.search.filtering() || len(cleared.rows()) != 3 {
		t.Errorf("esc left %d sessions and filtering=%v, want the whole list back",
			len(cleared.rows()), cleared.search.filtering())
	}
	if cleared.selected.id != "" {
		t.Error("the esc that clears a filter must not also quit ccr")
	}
}

func TestPickerFilterMatchingNothingLeavesNothingToActOn(t *testing.T) {
	m := pickerModel{sessions: []sessionEntry{{id: "aaa"}}, width: 90, height: 30}
	typed := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

	for _, k := range []tea.KeyPressMsg{typed('/'), typed('z'), typed('z')} {
		updated, _ := m.Update(k)
		m = updated.(pickerModel)
	}
	if got := len(m.rows()); got != 0 {
		t.Fatalf("%d sessions showing, want none", got)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "no match") {
		t.Error("the prompt should say nothing matched")
	}

	// enter, i and v have nothing to act on, and must not panic or resume
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m2.(pickerModel).selected.id != "" {
		t.Error("enter resumed a session that the filter is not showing")
	}
	for _, r := range []rune{'i', 'v'} {
		updated, _ := m.Update(tea.KeyPressMsg{Code: r})
		pm := updated.(pickerModel)
		if pm.viewer != nil || pm.preview.servingURL != "" || pm.statusMsg != "" {
			t.Errorf("%c acted with no session showing: viewer=%v url=%q status=%q",
				r, pm.viewer != nil, pm.preview.servingURL, pm.statusMsg)
		}
	}
}

// The keys the list uses for movement have to reach the query while it is
// being typed, rather than moving the cursor.
func TestPickerSearchTakesTypedKeysNotCommands(t *testing.T) {
	sessions := []sessionEntry{{id: "napkin"}, {id: "other"}, {id: "third"}}
	m := pickerModel{sessions: sessions, width: 90, height: 30}

	updated, _ := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = updated.(pickerModel)
	for _, r := range "nap" {
		updated, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = updated.(pickerModel)
	}

	if m.search.query != "nap" {
		t.Errorf("query = %q, want %q: n and p are movement keys but typed text here", m.search.query, "nap")
	}
	if got := len(m.rows()); got != 1 {
		t.Errorf("%d sessions showing, want the one matching %q", got, m.search.query)
	}
}

// Moving the cursor must not search for and re-read every session file it
// passes over: the listing already read them. A file that has changed
// since is read again, so a running session's preview stays current.
func TestLoadPreviewReusesWhatTheListingRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-a.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"ai-title","aiTitle":"on disk"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := collectSessionsInDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("collectSessionsInDir = %+v, %v", entries, err)
	}
	if entries[0].file.path != path || entries[0].file.info == nil || entries[0].file.info.aiTitle != "on disk" {
		t.Fatalf("listed file = %+v, want the path and what was read from it", entries[0].file)
	}
	// stand in for the read, to see whether the preview uses it
	listed := *entries[0].file.info
	listed.aiTitle = "from the listing"
	entries[0].file.info = &listed

	m := newPickerModel(entries)
	if m.preview.aiTitle != "from the listing" {
		t.Errorf("aiTitle = %q, want what the listing read reused", m.preview.aiTitle)
	}

	if err := os.WriteFile(path, []byte(`{"type":"ai-title","aiTitle":"changed since"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.preview.sessionID = "" // force a reload
	m.loadPreview()
	if m.preview.aiTitle != "changed since" {
		t.Errorf("aiTitle = %q, want the file read again once it changed", m.preview.aiTitle)
	}
}
