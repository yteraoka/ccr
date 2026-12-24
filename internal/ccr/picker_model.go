package ccr

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"
)

var (
	selectedRowStyle = lipgloss.NewStyle().Reverse(true)
	headerRowStyle   = lipgloss.NewStyle().Bold(true).Underline(true)
	legendStyle      = lipgloss.NewStyle().Faint(true)
)

const promptBullet = "·" // U+00B7 MIDDLE DOT, representable in Latin-1

const keyLegend = "j/k/n/p: move  space/b: page  /: filter  s: history  enter: resume  c: change dir  i: jsonl  q: quit"

// previewData is everything the bottom pane shows about the highlighted
// session. sessionID doubles as loadPreview's cache key: it is filled in
// even when reading the session failed, so a broken session is not re-read
// on every keystroke.
type previewData struct {
	sessionID string
	cwd       string
	// cwdGone says cwd no longer exists, so Enter asks where to resume.
	cwdGone bool
	// configDir is the config directory the session was found in, shown
	// only when sessions are listed from more than one.
	configDir  string
	size       int64
	aiTitle    string
	prompts    []string
	start      time.Time
	end        time.Time
	tokens     tokenUsage
	servingURL string
	err        error
}

// pickerModel is the bubbletea model backing the interactive session
// picker: the top pane lists sessions sorted by recency, the bottom pane
// previews the cwd and recent messages of whichever session is highlighted.
type pickerModel struct {
	sessions []sessionEntry
	cursor   int
	width    int
	height   int

	preview previewData

	// viewer is the full-screen jsonl preview while it is open; the picker
	// stays underneath it and is shown again when it closes.
	viewer *jsonlViewer

	// history is the prompt/answer search screen once s has opened it. It
	// is kept when closed, so s brings the last search back.
	history *historyView
	// global is -g: the history screen then searches every project too.
	global bool

	// search is the "/" filter. The cursor and every key walk the rows it
	// leaves showing (rows), not the whole list.
	search incrementalSearch

	statusMsg string

	// relocate is the prompt asking where to resume a session, because of c
	// or because its directory is gone, while it is open.
	relocate *relocatePrompt

	// noBrowser keeps v from shelling out to a browser, showing the
	// transcript URL in the status line instead. Its zero value is the
	// normal behavior, so a picker built without it still opens a browser.
	noBrowser bool

	// showConfigDir adds the session's config directory to the preview,
	// which only tells sessions apart when more than one is listed.
	showConfigDir bool

	selected sessionEntry
}

func newPickerModel(sessions []sessionEntry) pickerModel {
	m := pickerModel{sessions: sessions}
	m.loadPreview()
	return m
}

func (m pickerModel) Init() tea.Cmd {
	return nil
}

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case historyResultsMsg:
		if m.history != nil {
			m.history.finish(msg)
		}

	case tea.KeyPressMsg:
		if m.relocate != nil {
			entry, done, ok := m.relocate.key(msg.String(), msg.Text)
			switch {
			case ok:
				m.relocate, m.selected = nil, entry
				return m, tea.Quit
			case done:
				m.relocate = nil
			}
			return m, nil
		}
		if m.viewer != nil {
			if m.viewer.update(msg.String(), msg.Text, m.viewWidth(), m.viewHeight()) {
				m.viewer = nil
			}
			return m, nil
		}
		if m.history != nil && m.history.open {
			return m.updateHistory(msg)
		}
		if changed, handled := m.search.key(msg.String(), msg.Text); handled {
			if changed {
				m.refilter()
			}
			return m, nil
		}
		switch msg.String() {
		case "esc":
			// esc drops the filter first, and only then leaves ccr
			if m.search.filtering() {
				m.search.clear()
				m.refilter()
				return m, nil
			}
			return m, tea.Quit
		case "ctrl+c", "q":
			return m, tea.Quit
		case "/":
			m.search.begin()
		case "s":
			if m.history == nil {
				m.history = newHistoryView(m.global)
			} else {
				m.history.open, m.history.typing = true, true
			}
		// n and p step a line in the jsonl viewer, so they do the same here
		case "up", "k", "p":
			m.moveCursor(-1)
		case "down", "j", "n":
			m.moveCursor(1)
		case "pgup", "ctrl+u", "b", "backspace":
			m.moveCursor(-m.listRowCount())
		case "pgdown", "ctrl+d", "space":
			m.moveCursor(m.listRowCount())
		case "home", "g":
			m.moveCursor(-len(m.rows()))
		case "end", "G":
			m.moveCursor(len(m.rows()))
		case "enter":
			session, ok := m.current()
			if !ok {
				return m, nil
			}
			return m.resume(session)
		case "c":
			session, ok := m.current()
			if !ok {
				return m, nil
			}
			m.statusMsg = ""
			if err := m.askWhereToResume(session); err != nil {
				m.statusMsg = "error: " + err.Error()
			}
		case "i":
			session, ok := m.current()
			if !ok {
				return m, nil
			}
			viewer, err := openJSONLViewer(session)
			if err != nil {
				m.statusMsg = "error: " + err.Error()
			} else {
				m.viewer, m.statusMsg = viewer, ""
			}
		case "v":
			session, ok := m.current()
			if !ok {
				return m, nil
			}
			m.preview.servingURL, m.statusMsg = m.openTranscript(session.id)
		}
	}
	return m, nil
}

// resume ends the picker on entry, to be resumed, unless the directory it
// ran in is gone: then it first asks for another one to move it to.
func (m pickerModel) resume(entry sessionEntry) (tea.Model, tea.Cmd) {
	if entry.cwdGone() && m.askWhereToResume(entry) == nil {
		return m, nil
	}
	m.selected = entry
	return m, tea.Quit
}

// askWhereToResume opens the prompt for the folder to move entry to and
// resume it in.
func (m *pickerModel) askWhereToResume(entry sessionEntry) error {
	path, err := entry.sessionFile()
	if err != nil {
		return err
	}
	m.relocate = newRelocatePrompt(entry, path)
	return nil
}

// openTranscript serves sessionID's transcript and opens it in a browser
// (unless -n), returning its URL and the status line to show.
func (m pickerModel) openTranscript(sessionID string) (url, status string) {
	url, opened, err := serveAndOpenTranscript(sessionID, m.noBrowser)
	switch {
	case err != nil:
		return url, "error: " + err.Error()
	case opened:
		return url, ""
	}
	// No browser was opened, either because -n asked for that or because
	// this machine has no opener. The URL is then the whole point of
	// pressing v, so put it where it can be read and copied.
	return url, "serving at " + url
}

// loadPreview reads the currently highlighted session's file so the
// preview pane can show its directory, file size, and recent prompts.
func (m *pickerModel) loadPreview() {
	session, ok := m.current()
	if !ok {
		m.preview = previewData{}
		return
	}
	id := session.id
	if url, ok := runningTranscriptServerURL(id); ok {
		m.preview.servingURL = url
	} else {
		m.preview.servingURL = ""
	}
	if id == m.preview.sessionID {
		return
	}
	m.preview.sessionID = id

	path, err := session.sessionFile()
	if err != nil {
		m.resetPreview(err)
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		m.resetPreview(err)
		return
	}
	// a session that has not changed since it was listed is not read again
	parsed, err := session.sessionInfoAt(path, info.Size(), info.ModTime())
	if err != nil {
		m.resetPreview(err)
		return
	}
	configDir := ""
	if m.showConfigDir {
		configDir = session.configDir
	}
	m.preview = previewData{
		sessionID:  id,
		cwd:        parsed.cwd,
		cwdGone:    parsed.cwd != "" && !dirExists(parsed.cwd),
		configDir:  configDir,
		size:       info.Size(),
		aiTitle:    parsed.aiTitle,
		prompts:    parsed.prompts,
		start:      parsed.startTime,
		end:        parsed.endTime,
		tokens:     parsed.usage,
		servingURL: m.preview.servingURL,
	}
}

// resetPreview drops everything the preview pane shows about the current
// session except the id it was read from and its serving URL, recording err
// (nil for "no error, just nothing to show yet").
func (m *pickerModel) resetPreview(err error) {
	m.preview = previewData{
		sessionID:  m.preview.sessionID,
		servingURL: m.preview.servingURL,
		err:        err,
	}
}

// viewWidth and viewHeight are the terminal size the views are drawn at,
// falling back to a sane default before the first WindowSizeMsg arrives.
func (m pickerModel) viewWidth() int {
	if m.width <= 0 {
		return 80
	}
	return m.width
}

func (m pickerModel) viewHeight() int {
	if m.height <= 0 {
		return 24
	}
	return m.height
}

// searchText is what "/" matches a session against: the id and the
// directory it ran in, which is what the row shows.
func (m pickerModel) searchText(i int) string {
	return m.sessions[i].id + " " + m.sessions[i].cwd
}

// rows are the sessions currently on show: all of them until a filter
// narrows it.
func (m *pickerModel) rows() []int {
	return m.search.rows(len(m.sessions), m.searchText)
}

// visibleSessions is what the list draws, in the order it draws them.
func (m *pickerModel) visibleSessions() []sessionEntry {
	rows := m.rows()
	out := make([]sessionEntry, 0, len(rows))
	for _, i := range rows {
		out = append(out, m.sessions[i])
	}
	return out
}

// current is the session the cursor is on, and whether there is one: a
// filter that matches nothing leaves none.
func (m *pickerModel) current() (sessionEntry, bool) {
	rows := m.rows()
	if m.cursor < 0 || m.cursor >= len(rows) {
		return sessionEntry{}, false
	}
	return m.sessions[rows[m.cursor]], true
}

// refilter follows a change of the query (rows works out the rows it
// leaves), putting the cursor back at the top: the rows under it are not
// the ones it was on.
func (m *pickerModel) refilter() {
	m.cursor = 0
	m.loadPreview()
}

// paneHeights splits the terminal between the session list and the preview
// under it. Update needs the same split as View: a page has to move the
// cursor by exactly what the list is showing.
func (m pickerModel) paneHeights() (list, preview int) {
	height := m.viewHeight()
	preview = height / 3
	if preview < 8 {
		preview = 8
	}
	list = height - preview - 2 // separator line + status footer line
	if list < 2 {
		list = 2
	}
	return list, preview
}

// listRowCount is how many sessions the list shows at once, which is how
// far one page moves.
func (m pickerModel) listRowCount() int {
	list, _ := m.paneHeights()
	if rows := list - 2; rows > 0 { // header line + key legend line
		return rows
	}
	return 1
}

// moveCursor moves the selection by delta, stopping at either end, and
// refreshes the preview for wherever it lands.
func (m *pickerModel) moveCursor(delta int) {
	next := m.cursor + delta
	if next < 0 {
		next = 0
	}
	if last := len(m.rows()) - 1; next > last {
		next = last
	}
	if next == m.cursor || next < 0 {
		return
	}
	m.cursor = next
	m.loadPreview()
}

// footerLine is the bottom line of the picker: the search prompt while one
// is running, and otherwise whatever status there is to report.
func (m pickerModel) footerLine() string {
	if m.relocate != nil {
		return m.relocate.prompt(m.viewWidth())
	}
	if m.search.showsPrompt() {
		return m.search.prompt(len(m.rows()), len(m.sessions))
	}
	return m.statusMsg
}

func (m pickerModel) View() tea.View {
	width, height := m.viewWidth(), m.viewHeight()

	if m.viewer != nil {
		v := tea.NewView(m.viewer.view(width, height))
		v.AltScreen = true
		return v
	}
	if m.history != nil && m.history.open {
		footer := ""
		if m.relocate != nil {
			footer = m.relocate.prompt(width)
		}
		v := tea.NewView(m.history.view(width, height, footer))
		v.AltScreen = true
		return v
	}

	listHeight, previewHeight := m.paneHeights()

	content := listView(m.visibleSessions(), m.cursor, listHeight, width) + "\n" +
		strings.Repeat("─", width) + "\n" +
		previewView(m.preview, previewHeight, width) + "\n" +
		truncate(m.footerLine(), width)

	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

const (
	// fullIDWidth is the length of a session id (a UUID); shortIDWidth is
	// what it collapses to, git-style, on a terminal too narrow to show
	// both the full id and a usable CWD column.
	fullIDWidth  = 36
	shortIDWidth = 8
	// minCwdWidth is how many columns CWD must keep before the session id
	// is shortened to make room for it.
	minCwdWidth = 20
)

// rowPrefixWidth is how many columns a row spends before CWD when the
// session id column is idWidth wide (the other columns plus their gutters).
func rowPrefixWidth(idWidth int) int {
	return 16 + 2 + idWidth + 2 + 7 + 2 + 8 + 2
}

// listIDWidth returns the width of the SESSION ID column: the full id when
// the terminal can still give CWD a usable column, otherwise a short prefix.
// Session ids are unique enough in their first few characters to tell rows
// apart, while CWD is often the only thing distinguishing sessions from
// different projects under `ccr -g`.
func listIDWidth(width int) int {
	if width >= rowPrefixWidth(fullIDWidth)+minCwdWidth {
		return fullIDWidth
	}
	return shortIDWidth
}

func formatRow(idWidth int, timestamp, id, pid, tokens, cwdBasename string) string {
	return fmt.Sprintf("%-16s  %-*s  %7s  %8s  %s", timestamp, idWidth, runewidth.Truncate(id, idWidth, ""), pid, tokens, cwdBasename)
}

func listView(sessions []sessionEntry, cursor, height, width int) string {
	idWidth := listIDWidth(width)
	idHeader := "SESSION ID"
	if idWidth < len(idHeader) {
		idHeader = "ID"
	}
	header := headerRowStyle.Render(truncate(formatRow(idWidth, "TIMESTAMP", idHeader, "PID", "TOKENS", "CWD"), width))
	legend := legendStyle.Render(truncate(keyLegend, width))

	rowHeight := height - 2 // header line + key legend line
	if rowHeight < 0 {
		rowHeight = 0
	}

	start := 0
	if cursor >= rowHeight {
		start = cursor - rowHeight + 1
	}
	end := start + rowHeight
	if end > len(sessions) {
		end = len(sessions)
	}

	lines := make([]string, 0, rowHeight)
	for i := start; i < end; i++ {
		s := sessions[i]
		basename := ""
		if s.cwd != "" {
			basename = filepath.Base(s.cwd)
		}
		pid := ""
		if s.pid != 0 {
			pid = strconv.Itoa(s.pid)
		}
		line := truncate(formatRow(idWidth, s.timestamp.Local().Format("2006-01-02 15:04"), s.id, pid, humanCount(s.tokens), basename), width)
		if i == cursor {
			line = selectedRowStyle.Render(line)
		}
		lines = append(lines, line)
	}
	for len(lines) < rowHeight {
		lines = append(lines, "")
	}
	return strings.Join(append(append([]string{header}, lines...), legend), "\n")
}

func previewView(p previewData, height, width int) string {
	if p.err != nil {
		return truncate("error: "+p.err.Error(), width)
	}

	// The list shortens the session id on narrow terminals, so the preview
	// always carries the full one.
	// "(gone)" goes before the path so a long one cannot truncate it away
	directory := "Directory: " + p.cwd
	if p.cwdGone {
		directory = "Directory: (gone) " + p.cwd
	}
	lines := []string{
		truncate("Session: "+p.sessionID, width),
		truncate(directory, width),
	}
	if p.configDir != "" {
		lines = append(lines, truncate("Config: "+p.configDir, width))
	}
	if p.aiTitle != "" {
		lines = append(lines, truncate("Title: "+p.aiTitle, width))
	}
	lines = append(lines, truncate("Size: "+humanSize(p.size), width))
	lines = append(lines, truncate("Tokens: "+formatTokenUsage(p.tokens), width))
	if !p.start.IsZero() {
		lines = append(lines, truncate("Started: "+p.start.Local().Format("2006-01-02 15:04:05"), width))
	}
	if !p.end.IsZero() {
		lines = append(lines, truncate("Ended:   "+p.end.Local().Format("2006-01-02 15:04:05"), width))
	}
	if p.servingURL != "" {
		lines = append(lines, truncate("Serving at: "+p.servingURL, width))
	}
	if len(p.prompts) > 0 {
		lines = append(lines, "", truncate("Prompts:", width))
		bulletWidth := runewidth.StringWidth(promptBullet)
		promptWidth := width - bulletWidth
		if promptWidth < 1 {
			promptWidth = 1
		}
		indent := strings.Repeat(" ", bulletWidth)
		for _, prompt := range p.prompts {
			first := true
			for _, l := range strings.Split(prompt, "\n") {
				for _, wl := range wrap(l, promptWidth) {
					prefix := indent
					if first {
						prefix = promptBullet
						first = false
					}
					lines = append(lines, prefix+wl)
				}
			}
		}
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

// humanSize formats n bytes as a human-readable size using binary (1024)
// units, e.g. "12.3 KB", "1.2 MB".
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n2 := n / unit; n2 >= unit; n2 /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// formatTokenUsage renders a session's cumulative token usage as its total
// followed by the per-kind breakdown, e.g.
// "1.2M (in 4.0K / out 24.1K / cache write 132.0K / cache read 1.1M)".
// "input"/"output" are abbreviated to keep the whole line inside 80 columns.
func formatTokenUsage(u tokenUsage) string {
	return fmt.Sprintf("%s (in %s / out %s / cache write %s / cache read %s)",
		humanCount(u.total()), humanCount(u.input), humanCount(u.output),
		humanCount(u.cacheCreation), humanCount(u.cacheRead))
}

const countUnits = "KMGTPE"

// humanCount formats n using decimal (1000) units with one decimal place
// once it reaches four digits, e.g. "999", "1.5K", "2.3M".
func humanCount(n int) string {
	const unit = 1000
	if n < unit {
		return strconv.Itoa(n)
	}
	div, exp := int64(unit), 0
	for n2 := int64(n) / unit; n2 >= unit; n2 /= unit {
		div *= unit
		exp++
	}
	// The unit is picked before %.1f rounds, so a value just shy of the
	// next one (999_999) would print as "1000.0K"; roll it over instead.
	v := float64(n) / float64(div)
	if v >= 999.95 && exp < len(countUnits)-1 {
		v /= unit
		exp++
	}
	return fmt.Sprintf("%.1f%c", v, countUnits[exp])
}

// wrap splits s into lines that each fit within width display columns
// (wide East Asian characters count as 2), so long prompt text wraps onto
// multiple lines instead of overflowing or being cut off.
func wrap(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	return strings.Split(runewidth.Wrap(s, width), "\n")
}

// truncate cuts s to at most width display columns, appending "…" if it
// had to cut.
func truncate(s string, width int) string {
	if width <= 0 {
		return s
	}
	// runewidth measures all of s before cutting it, and a jsonl line can
	// be megabytes long. When a prefix of s is already too wide, cutting it
	// gives the same result; only when it is not (a run of zero-width
	// characters, say) does all of s have to be measured.
	if limit := (width + 1) * utf8.UTFMax * 4; len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		if prefix := s[:cut]; runewidth.StringWidth(prefix) > width {
			return runewidth.Truncate(prefix, width, "…")
		}
	}
	return runewidth.Truncate(s, width, "…")
}
