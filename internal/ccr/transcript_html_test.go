package ccr

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/chroma/v3/lexers"
)

func TestBuildUnifiedDiff(t *testing.T) {
	hunks := []structuredPatchHunk{
		{
			OldStart: 11, OldLines: 3, NewStart: 11, NewLines: 4,
			Lines: []string{" a", "+b", " c"},
		},
	}
	got := buildUnifiedDiff(hunks)
	want := "@@ -11,3 +11,4 @@\n a\n+b\n c\n"
	if got != want {
		t.Errorf("buildUnifiedDiff = %q, want %q", got, want)
	}
}

func TestStripLineNumbers(t *testing.T) {
	in := "1\tpackage main\n2\t\n3\tfunc main() {}\n"
	want := "package main\n\nfunc main() {}\n"
	if got := stripLineNumbers(in); got != want {
		t.Errorf("stripLineNumbers = %q, want %q", got, want)
	}
}

func TestExtractResultTextString(t *testing.T) {
	got := extractResultText([]byte(`"hello world"`))
	if got != "hello world" {
		t.Errorf("extractResultText = %q, want %q", got, "hello world")
	}
}

func TestExtractResultTextBlocks(t *testing.T) {
	raw := []byte(`[{"type":"text","text":"line one"},{"type":"text","text":"line two"}]`)
	got := extractResultText(raw)
	want := "line one\nline two"
	if got != want {
		t.Errorf("extractResultText = %q, want %q", got, want)
	}
}

func TestFallbackDiffText(t *testing.T) {
	got := fallbackDiffText("old", "new")
	want := "-old\n+new\n"
	if got != want {
		t.Errorf("fallbackDiffText = %q, want %q", got, want)
	}
}

func TestRenderCodeBlockCollapsesLongContent(t *testing.T) {
	var lines []string
	for i := 0; i < 50; i++ {
		lines = append(lines, "line")
	}
	code := strings.Join(lines, "\n")

	got := renderCodeBlock(code, "text")
	if !strings.Contains(got, "<details>") {
		t.Error("expected long content to be wrapped in <details>")
	}
}

func TestRenderCodeBlockShortContentNotCollapsed(t *testing.T) {
	got := renderCodeBlock("echo hi", "bash")
	if strings.Contains(got, "<details>") {
		t.Error("short content should not be collapsed")
	}
	if got == "" {
		t.Error("expected non-empty output")
	}
}

func TestRenderCodeBlockEmpty(t *testing.T) {
	if got := renderCodeBlock("", "text"); got != "" {
		t.Errorf("renderCodeBlock(empty) = %q, want empty string", got)
	}
}

func TestRenderCollapsedCodeBlockAlwaysCollapsesShortContent(t *testing.T) {
	got := renderCollapsedCodeBlock("hi", "text", "Output")
	if !strings.Contains(got, "<details>") {
		t.Error("renderCollapsedCodeBlock should always wrap in <details>, even for short content")
	}
	if !strings.Contains(got, "<summary>Output</summary>") {
		t.Errorf("expected summary label %q in output: %s", "Output", got)
	}
	if strings.Contains(got, " open") {
		t.Error("expected <details> to be closed by default")
	}
}

func TestRenderCollapsedCodeBlockEmpty(t *testing.T) {
	if got := renderCollapsedCodeBlock("", "text", "Output"); got != "" {
		t.Errorf("renderCollapsedCodeBlock(empty) = %q, want empty string", got)
	}
}

func TestRenderMarkdownBasic(t *testing.T) {
	got := renderMarkdown("**bold**")
	if !strings.Contains(got, "<strong>bold</strong>") {
		t.Errorf("renderMarkdown = %q, expected <strong>bold</strong>", got)
	}
}

// Tags in message text are content, not markup: they must reach the page
// as the characters they were written with.
func TestRenderMarkdownEscapesInlineHTML(t *testing.T) {
	got := renderMarkdown("an inline <b>tag</b> and <img src=x onerror=alert(1)>")
	want := "an inline &lt;b&gt;tag&lt;/b&gt; and &lt;img src=x onerror=alert(1)&gt;"
	if !strings.Contains(got, want) {
		t.Errorf("renderMarkdown = %q, want it to contain %q", got, want)
	}
}

func TestRenderMarkdownEscapesHTMLBlock(t *testing.T) {
	got := renderMarkdown("<system-reminder>\nline one\n</system-reminder>")
	want := `<div class="raw-html">&lt;system-reminder&gt;` + "\nline one\n" + `&lt;/system-reminder&gt;</div>`
	if !strings.Contains(got, want) {
		t.Errorf("renderMarkdown = %q, want it to contain %q", got, want)
	}
	// goldmark's own no-unsafe rendering drops the block for this comment.
	if strings.Contains(got, "omitted") {
		t.Errorf("renderMarkdown = %q, want the raw HTML kept, not omitted", got)
	}
}

func TestRenderMarkdownHighlightsFencedCode(t *testing.T) {
	got := renderMarkdown("```go\nfunc main() {}\n```")
	if !strings.Contains(got, `<span style="color:`) {
		t.Errorf("renderMarkdown = %q, want the code split into styled tokens", got)
	}
	// a language chroma has no lexer for is still shown, escaped
	got = renderMarkdown("```no-such-language\n<b>x</b>\n```")
	if !strings.Contains(got, "&lt;b&gt;x&lt;/b&gt;") {
		t.Errorf("renderMarkdown = %q, want the code kept and escaped", got)
	}
}

func TestPrettyJSON(t *testing.T) {
	got := prettyJSON([]byte(`{"a":1}`))
	want := "{\n  \"a\": 1\n}"
	if got != want {
		t.Errorf("prettyJSON = %q, want %q", got, want)
	}
}

func TestPrettyJSONInvalidReturnsRaw(t *testing.T) {
	got := prettyJSON([]byte(`not json`))
	if got != "not json" {
		t.Errorf("prettyJSON(invalid) = %q, want raw input echoed back", got)
	}
}

func TestGuessLexer(t *testing.T) {
	for in, want := range map[string]string{
		"bash":              "Bash",       // a lexer name
		"main.go":           "Go",         // a file path, by its extension
		"/src/app/index.ts": "TypeScript", //
		"":                  lexers.Fallback.Config().Name,
		"no-such-thing.zzz": lexers.Fallback.Config().Name,
	} {
		if l := guessLexer(in); l == nil || l.Config().Name != want {
			t.Errorf("guessLexer(%q) = %v, want the %s lexer", in, l, want)
		}
	}
}

func TestHighlightCode(t *testing.T) {
	if got := highlightCode("   ", "bash"); got != "" {
		t.Errorf("highlightCode(blank) = %q, want empty string", got)
	}
	// highlighted means split into styled tokens, not just echoed back
	got := highlightCode("echo hi", "bash")
	if !strings.Contains(got, "echo") || !strings.Contains(got, "<span") {
		t.Errorf("highlightCode = %q, want the code split into styled tokens", got)
	}
	// and markup in the code is escaped rather than passed through
	if got := highlightCode("<b>x</b>", "text"); strings.Contains(got, "<b>") {
		t.Errorf("highlightCode = %q, want the markup escaped", got)
	}
}

func TestToolCard(t *testing.T) {
	got := toolCard("Bash", "Bash", "<pre>body</pre>", false)
	if !strings.Contains(got, "tool-card") || strings.Contains(got, "tool-card-error") {
		t.Errorf("toolCard(isError=false) = %q, want tool-card without error class", got)
	}
	if !strings.Contains(got, "Bash") || !strings.Contains(got, "<pre>body</pre>") {
		t.Errorf("toolCard = %q, want title and body present", got)
	}
}

func TestToolCardError(t *testing.T) {
	got := toolCard("Bash", "Bash", "body", true)
	if !strings.Contains(got, "tool-card-error") {
		t.Errorf("toolCard(isError=true) = %q, want tool-card-error class", got)
	}
}

func TestRenderGenericOutcomeEmpty(t *testing.T) {
	if got := renderGenericOutcome(toolOutcome{}); got != "" {
		t.Errorf("renderGenericOutcome(empty) = %q, want empty string", got)
	}
}

func TestRenderGenericOutcomeError(t *testing.T) {
	got := renderGenericOutcome(toolOutcome{resultContent: []byte(`"boom"`), isError: true})
	if !strings.Contains(got, "<summary>Error</summary>") {
		t.Errorf("renderGenericOutcome(isError) = %q, want Error summary", got)
	}
	if !strings.Contains(got, "boom") {
		t.Errorf("renderGenericOutcome = %q, want it to contain the result text", got)
	}
}

func TestRenderToolUseBash(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Bash",
		input:    []byte(`{"command":"echo hi","description":"say hi"}`),
		outcome: &toolOutcome{
			toolUseResult: []byte(`{"stdout":"hi\n","stderr":""}`),
		},
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "Bash — say hi") {
		t.Errorf("renderToolUse(Bash) = %q, want title with description", got)
	}
	if !strings.Contains(got, "echo") || !strings.Contains(got, "hi") {
		t.Errorf("renderToolUse(Bash) = %q, want command rendered", got)
	}
	if !strings.Contains(got, "Output") {
		t.Errorf("renderToolUse(Bash) = %q, want Output section for stdout", got)
	}
}

func TestRenderToolUseBashFallsBackToGenericOutcome(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Bash",
		input:    []byte(`{"command":"false"}`),
		outcome: &toolOutcome{
			resultContent: []byte(`"boom"`),
			isError:       true,
		},
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "tool-card-error") {
		t.Errorf("renderToolUse(Bash error) = %q, want tool-card-error", got)
	}
	if !strings.Contains(got, "boom") {
		t.Errorf("renderToolUse(Bash error) = %q, want fallback result text", got)
	}
}

func TestRenderToolUseEditWithStructuredPatch(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Edit",
		input:    []byte(`{"file_path":"/tmp/foo.go","old_string":"a","new_string":"b"}`),
		outcome: &toolOutcome{
			toolUseResult: []byte(`{"structuredPatch":[{"oldStart":1,"oldLines":1,"newStart":1,"newLines":1,"lines":["-a","+b"]}]}`),
		},
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "/tmp/foo.go") {
		t.Errorf("renderToolUse(Edit) = %q, want file path in title", got)
	}
	if !strings.Contains(got, "@@ -1,1 +1,1 @@") {
		t.Errorf("renderToolUse(Edit) = %q, want structured patch hunk header", got)
	}
}

func TestRenderToolUseEditFallsBackToNaiveDiff(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Edit",
		input:    []byte(`{"file_path":"/tmp/foo.go","old_string":"old","new_string":"new"}`),
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "-old") || !strings.Contains(got, "+new") {
		t.Errorf("renderToolUse(Edit, no outcome) = %q, want naive diff", got)
	}
}

func TestRenderToolUseWritePrefersOutcomeContent(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Write",
		input:    []byte(`{"file_path":"/tmp/new.txt","content":"input content"}`),
		outcome: &toolOutcome{
			toolUseResult: []byte(`{"content":"result content"}`),
		},
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "result content") {
		t.Errorf("renderToolUse(Write) = %q, want outcome content preferred over input", got)
	}
}

func TestRenderToolUseReadPrefersStructuredResult(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Read",
		input:    []byte(`{"file_path":"/tmp/existing.go"}`),
		outcome: &toolOutcome{
			toolUseResult: []byte(`{"file":{"content":"package main"}}`),
		},
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "package") || !strings.Contains(got, "main") {
		t.Errorf("renderToolUse(Read) = %q, want file content rendered", got)
	}
}

func TestRenderToolUseReadFallsBackToGenericResultText(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Read",
		input:    []byte(`{"file_path":"/tmp/existing.go"}`),
		outcome: &toolOutcome{
			resultContent: []byte(`"1\tpackage main\n"`),
		},
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "package") || !strings.Contains(got, "main") {
		t.Errorf("renderToolUse(Read fallback) = %q, want file content rendered", got)
	}
	if strings.Contains(got, "1\tpackage") {
		t.Errorf("renderToolUse(Read fallback) = %q, want line numbers stripped", got)
	}
}

func TestRenderToolUseGenericTool(t *testing.T) {
	b := transcriptBlock{
		kind:     "tool_use",
		toolName: "Glob",
		input:    []byte(`{"pattern":"*.go"}`),
	}
	got := renderToolUse(b)
	if !strings.Contains(got, "Glob") {
		t.Errorf("renderToolUse(Glob) = %q, want tool name as title", got)
	}
	if !strings.Contains(got, "*.go") {
		t.Errorf("renderToolUse(Glob) = %q, want pretty-printed input", got)
	}
}

func TestRenderToolUseGenericToolNoName(t *testing.T) {
	b := transcriptBlock{kind: "tool_use", input: []byte(`{}`)}
	got := renderToolUse(b)
	if !strings.Contains(got, "Tool") {
		t.Errorf("renderToolUse(no name) = %q, want fallback title \"Tool\"", got)
	}
}

func TestRenderEntryUnknownRole(t *testing.T) {
	if got := renderEntry(transcriptEntry{role: "system"}, subagentLinker{}); got != "" {
		t.Errorf("renderEntry(unknown role) = %q, want empty string", got)
	}
}

func TestRenderEntryDispatchesByRole(t *testing.T) {
	userEntry := transcriptEntry{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi"}}}
	if got := renderEntry(userEntry, subagentLinker{}); !strings.Contains(got, "🐰 Human") {
		t.Errorf("renderEntry(user) = %q, want it to dispatch to renderUserEntry", got)
	}

	assistantEntry := transcriptEntry{role: "assistant", blocks: []transcriptBlock{{kind: "text", text: "hi"}}}
	if got := renderEntry(assistantEntry, subagentLinker{}); !strings.Contains(got, "kind-icon") || !strings.Contains(got, "Claude") {
		t.Errorf("renderEntry(assistant) = %q, want it to dispatch to renderAssistantEntry", got)
	}
}

func TestBuildSessionHTMLMissingFile(t *testing.T) {
	if _, err := buildSessionHTML("id", filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Fatal("expected an error for a missing session file")
	}
}

func TestBuildSessionHTMLValid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	content := `{"type":"user","cwd":"/tmp/proj","timestamp":"2026-01-01T00:00:00Z","message":{"content":"hello"}}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := buildSessionHTML("session-1", path)
	if err != nil {
		t.Fatalf("buildSessionHTML: %v", err)
	}
	if !strings.Contains(got, "hello") || !strings.Contains(got, "/tmp/proj") {
		t.Errorf("buildSessionHTML output missing expected content: %q", got)
	}
}

func TestRenderUserEntryHuman(t *testing.T) {
	e := transcriptEntry{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi there"}}}
	got := renderUserEntry(e, subagentLinker{})
	if !strings.Contains(got, "🐰 Human") {
		t.Errorf("renderUserEntry = %q, want Human label", got)
	}
	if !strings.Contains(got, "hi there") {
		t.Errorf("renderUserEntry = %q, want message text", got)
	}
}

func TestRenderUserEntryMeta(t *testing.T) {
	e := transcriptEntry{role: "user", isMeta: true, blocks: []transcriptBlock{{kind: "text", text: "note"}}}
	got := renderUserEntry(e, subagentLinker{})
	if !strings.Contains(got, "⚙️ System") {
		t.Errorf("renderUserEntry(isMeta) = %q, want System label", got)
	}
}

func TestRenderUserEntryNotification(t *testing.T) {
	e := transcriptEntry{
		role:           "user",
		isNotification: true,
		blocks:         []transcriptBlock{{kind: "text", text: "agent finished"}},
	}
	got := renderUserEntry(e, subagentLinker{})

	if !strings.Contains(got, "🔔 Notification") {
		t.Errorf("renderUserEntry(isNotification) = %q, want Notification label", got)
	}
	if strings.Contains(got, "🐰 Human") {
		t.Errorf("renderUserEntry(isNotification) = %q, must not be attributed to the human", got)
	}
	if !strings.Contains(got, "message-notification") {
		t.Errorf("renderUserEntry(isNotification) = %q, want the notification card class", got)
	}
}

func TestRenderAssistantEntryTextThinkingAndTool(t *testing.T) {
	e := transcriptEntry{
		role: "assistant",
		blocks: []transcriptBlock{
			{kind: "text", text: "hello"},
			{kind: "thinking", text: "pondering"},
			{kind: "tool_use", toolName: "Glob", input: []byte(`{}`)},
		},
	}
	got := renderAssistantEntry(e, subagentLinker{})
	if !strings.Contains(got, "kind-icon") || !strings.Contains(got, "Claude") {
		t.Errorf("renderAssistantEntry = %q, want Claude label", got)
	}
	if !strings.Contains(got, "hello") {
		t.Errorf("renderAssistantEntry = %q, want text block rendered", got)
	}
	if !strings.Contains(got, `class="thinking"`) || !strings.Contains(got, "pondering") {
		t.Errorf("renderAssistantEntry = %q, want thinking block rendered", got)
	}
	if !strings.Contains(got, "Glob") {
		t.Errorf("renderAssistantEntry = %q, want tool_use rendered", got)
	}
}

func TestRenderMessageCardWithTimestamp(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := renderMessageCard(messageCard{kind: lookupMessageKind("human"), ts: ts, body: "<p>hi</p>"})
	if !strings.Contains(got, "msg-time") {
		t.Errorf("renderMessageCard(non-zero ts) = %q, want a msg-time span", got)
	}
}

func TestRenderMessageCardWithoutTimestamp(t *testing.T) {
	got := renderMessageCard(messageCard{kind: lookupMessageKind("human"), body: "<p>hi</p>"})
	if strings.Contains(got, "msg-time") {
		t.Errorf("renderMessageCard(zero ts) = %q, want no msg-time span", got)
	}
}

func TestRenderTranscriptHTMLIncludesHeaderFields(t *testing.T) {
	meta := sessionHeaderInfo{
		sessionID: "session-1",
		cwd:       "/tmp/proj",
		aiTitle:   "My Session",
		startTime: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		endTime:   time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC),
	}
	entries := []transcriptEntry{
		{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi"}}},
	}
	got := renderTranscriptHTML(meta, entries)
	for _, want := range []string{"My Session", "/tmp/proj", "session-1", "Started:", "Ended:", "hi"} {
		if !strings.Contains(got, want) {
			t.Errorf("renderTranscriptHTML missing %q in output", want)
		}
	}
}

func TestRenderTranscriptHTMLTitleFallsBackToSessionID(t *testing.T) {
	meta := sessionHeaderInfo{sessionID: "session-1"}
	got := renderTranscriptHTML(meta, nil)
	if !strings.Contains(got, "<title>session-1</title>") {
		t.Errorf("renderTranscriptHTML = %q, want session id as title", got)
	}
}

func TestCollectFilterRowsCountsOnlyWhatIsPresent(t *testing.T) {
	entries := []transcriptEntry{
		{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi"}}},
		{role: "assistant", blocks: []transcriptBlock{
			{kind: "thinking", text: "hmm"},
			{kind: "tool_use", toolName: "Bash"},
			{kind: "tool_use", toolName: "Read"},
		}},
		{role: "assistant", blocks: []transcriptBlock{{kind: "tool_use", toolName: "Bash"}}},
	}

	kinds, tools := collectFilterRows(entries)

	kindCounts := map[string]int{}
	for _, r := range kinds {
		kindCounts[r.label] = r.count
	}
	if kindCounts["🐰 Human"] != 1 || kindCounts[lookupMessageKind("assistant").labelHTML()] != 2 || kindCounts["💭 Thinking"] != 1 {
		t.Errorf("kind rows = %+v, want 1 human, 2 assistant, 1 thinking", kinds)
	}
	// nothing in this transcript is a notification or a system note, so no
	// switch should be offered for them
	if _, ok := kindCounts["🔔 Notification"]; ok {
		t.Errorf("kind rows = %+v, want no Notification row when there are none", kinds)
	}
	if _, ok := kindCounts["⚙️ System"]; ok {
		t.Errorf("kind rows = %+v, want no System row when there are none", kinds)
	}

	if len(tools) != 2 {
		t.Fatalf("tool rows = %+v, want Bash and Read", tools)
	}
	// sorted by name, with each tool's call count
	if tools[0].label != "🖥️ Bash" || tools[0].count != 2 {
		t.Errorf("tools[0] = %+v, want Bash x2", tools[0])
	}
	if tools[1].label != "📖 Read" || tools[1].count != 1 {
		t.Errorf("tools[1] = %+v, want Read x1", tools[1])
	}
	if tools[0].selector != `[data-tool="Bash"]` {
		t.Errorf("tools[0].selector = %q, want a data-tool selector", tools[0].selector)
	}
}

func TestAttrSelectorEscapesValue(t *testing.T) {
	got := attrSelector("data-tool", `we"ird\name`)
	want := `[data-tool="we\"ird\\name"]`
	if got != want {
		t.Errorf("attrSelector = %q, want %q", got, want)
	}
}

func TestRenderTranscriptHTMLIncludesFilterPane(t *testing.T) {
	entries := []transcriptEntry{
		{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi"}}},
		{role: "assistant", blocks: []transcriptBlock{{kind: "tool_use", toolName: "Bash"}}},
	}
	got := renderTranscriptHTML(sessionHeaderInfo{sessionID: "s1"}, entries)

	for _, want := range []string{
		`class="filters"`,
		`data-sel="[data-kind=&#34;human&#34;]"`,
		`data-sel="[data-tool=&#34;Bash&#34;]"`,
		`data-kind="assistant"`,
		`data-tool="Bash"`,
		`id="filter-style"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("renderTranscriptHTML missing %q", want)
		}
	}
}

func TestRenderAssistantEntryShowsTokenUsage(t *testing.T) {
	e := transcriptEntry{
		role:     "assistant",
		blocks:   []transcriptBlock{{kind: "text", text: "hello"}},
		usage:    tokenUsage{input: 2, output: 144, cacheCreation: 29552},
		hasUsage: true,
	}
	got := renderAssistantEntry(e, subagentLinker{})

	if !strings.Contains(got, "msg-tokens") {
		t.Errorf("renderAssistantEntry = %q, want a token badge", got)
	}
	if !strings.Contains(got, "29.7K (in 2 / out 144 / cache write 29.6K / cache read 0)") {
		t.Errorf("renderAssistantEntry = %q, want the usage breakdown", got)
	}
}

func TestRenderAssistantEntryWithoutUsageHasNoTokenBadge(t *testing.T) {
	e := transcriptEntry{role: "assistant", blocks: []transcriptBlock{{kind: "text", text: "hello"}}}
	if got := renderAssistantEntry(e, subagentLinker{}); strings.Contains(got, "msg-tokens") {
		t.Errorf("renderAssistantEntry(no usage) = %q, want no token badge", got)
	}
}

// The four message kinds have to be tellable apart at a glance, so each
// carries its own card background rather than sharing the default white.
func TestPageCSSGivesEachMessageKindItsOwnBackground(t *testing.T) {
	backgrounds := map[string]string{}
	for _, k := range messageKinds {
		class := strings.TrimPrefix(k.cssClass, "message ")
		re := regexp.MustCompile(`\.` + regexp.QuoteMeta(class) + ` \{[^}]*background: (#[0-9a-fA-F]{6})`)
		m := re.FindStringSubmatch(pageCSS)
		if m == nil {
			t.Errorf("pageCSS has no background for .%s", class)
			continue
		}
		if prev, ok := backgrounds[m[1]]; ok {
			t.Errorf(".%s reuses %s, already used by .%s", class, m[1], prev)
		}
		backgrounds[m[1]] = class
	}
	if len(backgrounds) != len(messageKinds) {
		t.Errorf("got %d distinct card backgrounds, want one per kind (%d)", len(backgrounds), len(messageKinds))
	}
}

// The filter card is sticky, and a sticky element can only travel inside
// its parent's box. .filters therefore has to keep the full height of the
// flex row: constraining .layout's cross-axis alignment shrink-wraps the
// aside and silently stops the card from following the scroll.
func TestPageCSSLayoutDoesNotShrinkWrapFilterPane(t *testing.T) {
	layout := regexp.MustCompile(`(?s)\n\.layout \{(.*?)\n\}`).FindStringSubmatch(pageCSS)
	if layout == nil {
		t.Fatal("pageCSS has no .layout rule")
	}
	// strip comments before looking for the declaration
	body := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(layout[1], "")
	if strings.Contains(body, "align-items") {
		t.Errorf(".layout declares align-items (%q); that shrink-wraps .filters and breaks the sticky filter card", body)
	}

	inner := regexp.MustCompile(`(?s)\n\.filters-inner \{(.*?)\n\}`).FindStringSubmatch(pageCSS)
	if inner == nil {
		t.Fatal("pageCSS has no .filters-inner rule")
	}
	if !strings.Contains(inner[1], "position: sticky") {
		t.Errorf(".filters-inner = %q, want position: sticky so the pane follows the scroll", inner[1])
	}
}

func TestRenderTranscriptHTMLLinksSubagents(t *testing.T) {
	agents := []subagentInfo{
		{id: "a111", description: "/code-review", agentType: "general-purpose"},
		{id: "b222", description: "Explore the parser", toolUseID: "toolu_1"},
	}
	links := newSubagentLinker(agents, func(a subagentInfo) string { return subagentURL("s1", a.id) })
	entries := []transcriptEntry{
		// the tool call that spawned b222
		{role: "assistant", blocks: []transcriptBlock{
			{kind: "tool_use", toolName: "Task", toolUseID: "toolu_1"},
		}},
		// the report a111 sent back, which names itself by task-id
		{role: "user", isNotification: true, blocks: []transcriptBlock{
			{kind: "text", text: "<task-notification><task-id>a111</task-id><result>done</result></task-notification>"},
		}},
	}

	got := renderTranscriptHTML(sessionHeaderInfo{sessionID: "s1", agents: agents, links: links}, entries)

	for _, want := range []string{
		`href="/s1/subagents/b222"`, // inline, on the spawning tool call
		`href="/s1/subagents/a111"`, // inline, on the report it produced
		"Sub agents",                // and listed in the pane
		"Explore the parser",
		"/code-review",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("renderTranscriptHTML missing %q", want)
		}
	}
}

func TestRenderTranscriptHTMLWithoutSubagentsHasNoLinks(t *testing.T) {
	entries := []transcriptEntry{
		{role: "assistant", blocks: []transcriptBlock{{kind: "tool_use", toolName: "Task", toolUseID: "toolu_1"}}},
	}
	got := renderTranscriptHTML(sessionHeaderInfo{sessionID: "s1"}, entries)

	// look for the markup, not the stylesheet, which always defines the rules
	if strings.Contains(got, `class="subagent-link"`) {
		t.Error("renderTranscriptHTML emitted a sub agent link when there are none")
	}
	if strings.Contains(got, ">Sub agents<") {
		t.Error("renderTranscriptHTML emitted the Sub agents group when there are none")
	}
}

func TestBuildSubagentHTMLHasBackLink(t *testing.T) {
	sessionPath := writeSubagentFixture(t, map[string]string{
		"a111": `{"agentType":"general-purpose","name":"code-review","description":"/code-review"}`,
	})
	agent, ok := findSubagent(sessionPath, "a111")
	if !ok {
		t.Fatal("fixture agent not found")
	}

	got, err := buildSubagentHTML("session-1", agent)
	if err != nil {
		t.Fatalf("buildSubagentHTML: %v", err)
	}
	if !strings.Contains(got, `href="/session-1"`) {
		t.Errorf("buildSubagentHTML = %q, want a link back to the session", got)
	}
	if !strings.Contains(got, "/code-review") {
		t.Errorf("buildSubagentHTML = %q, want the agent named in the header", got)
	}
	// the sub agent's own turns render through the same pipeline
	if !strings.Contains(got, "done") {
		t.Errorf("buildSubagentHTML = %q, want the agent's messages rendered", got)
	}
}

func TestRenderMessagesFoldsRunsOfToolCalls(t *testing.T) {
	bash := func(cmd string) transcriptBlock {
		return transcriptBlock{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"` + cmd + `","description":"` + cmd + `"}`)}
	}
	entries := []transcriptEntry{
		{role: "user", blocks: []transcriptBlock{{kind: "text", text: "do it"}}},
		// three tool-only turns in a row: one group of three
		{role: "assistant", blocks: []transcriptBlock{bash("one")}},
		{role: "assistant", blocks: []transcriptBlock{bash("two")}},
		{role: "assistant", blocks: []transcriptBlock{bash("three")}},
		// a turn that also says something keeps its own card and breaks the run
		{role: "assistant", blocks: []transcriptBlock{{kind: "text", text: "here is why"}, bash("four")}},
		// a lone tool-only turn: folded, but not wrapped in a group
		{role: "assistant", blocks: []transcriptBlock{bash("five")}},
	}

	got := renderMessages(entries, subagentLinker{})

	if n := strings.Count(got, `class="tool-group"`); n != 1 {
		t.Errorf("got %d tool groups, want 1", n)
	}
	if !strings.Contains(got, `<span class="tool-group-count">3</span>`) {
		t.Errorf("group summary should say it holds 3 calls: %s", got)
	}
	if n := strings.Count(got, `<details class="tool-run`); n != 4 {
		t.Errorf("got %d folded runs, want 4 (3 grouped + 1 alone)", n)
	}
	// the turn with prose stays a normal assistant card, and the lone tool
	// call is not wrapped in a group of one
	if n := strings.Count(got, `class="message message-assistant"`); n != 1 {
		t.Errorf("got %d assistant cards, want 1 (only the turn with prose)", n)
	}
	// everything stays reachable: each command is still in the output
	for _, cmd := range []string{"one", "two", "three", "four", "five"} {
		if !strings.Contains(got, cmd) {
			t.Errorf("command %q missing from output", cmd)
		}
	}
}

func TestRenderToolRunSummaryCarriesTitleAndUsage(t *testing.T) {
	e := transcriptEntry{
		role: "assistant",
		blocks: []transcriptBlock{
			{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"ls","description":"list files"}`)},
		},
		usage:     tokenUsage{input: 2, output: 144},
		hasUsage:  true,
		timestamp: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}

	got := renderToolRun(e, subagentLinker{})

	// the summary has to say what the call was without being opened
	if !strings.Contains(got, "Bash — list files") {
		t.Errorf("renderToolRun = %q, want the call described in the summary", got)
	}
	if !strings.Contains(got, "msg-tokens") || !strings.Contains(got, "msg-time") {
		t.Errorf("renderToolRun = %q, want the turn's tokens and timestamp kept", got)
	}
	// collapsed by default
	if strings.Contains(got, "<details class=\"tool-run\" data-kind=\"assistant\" open") {
		t.Errorf("renderToolRun = %q, want it collapsed", got)
	}
}

func TestRenderToolRunKeepsFilterAndSubagentHooks(t *testing.T) {
	agents := []subagentInfo{{id: "a1", description: "Explore", toolUseID: "toolu_1"}}
	links := newSubagentLinker(agents, func(a subagentInfo) string { return subagentURL("s1", a.id) })
	e := transcriptEntry{role: "assistant", blocks: []transcriptBlock{
		{kind: "tool_use", toolName: "Task", toolUseID: "toolu_1"},
	}}

	got := renderToolRun(e, links)

	if !strings.Contains(got, `data-tool="Task"`) {
		t.Errorf("renderToolRun = %q, want the tool card still filterable", got)
	}
	if !strings.Contains(got, `href="/s1/subagents/a1"`) {
		t.Errorf("renderToolRun = %q, want the sub agent link kept", got)
	}
}

func TestToolTitleFallsBackToTheCommand(t *testing.T) {
	withDesc := transcriptBlock{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"ls -la","description":"list files"}`)}
	if got := toolTitle(withDesc); got != "Bash — list files" {
		t.Errorf("toolTitle(described) = %q, want the description", got)
	}

	// no description: the command says more than the bare tool name
	noDesc := transcriptBlock{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"go test ./...\nsecond line"}`)}
	if got := toolTitle(noDesc); got != "Bash — go test ./..." {
		t.Errorf("toolTitle(undescribed) = %q, want the command's first line", got)
	}

	// and a very long one is cut rather than pushing the summary off-screen
	long := transcriptBlock{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"` + strings.Repeat("x", 200) + `"}`)}
	got := toolTitle(long)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > toolTitleMaxRunes+len("Bash — ")+1 {
		t.Errorf("toolTitle(long) = %q (%d runes), want it truncated", got, len([]rune(got)))
	}

	empty := transcriptBlock{kind: "tool_use", toolName: "Bash", input: []byte(`{}`)}
	if got := toolTitle(empty); got != "Bash" {
		t.Errorf("toolTitle(no command) = %q, want %q", got, "Bash")
	}
}

func TestRenderToolRunDropsTheRedundantCardHeader(t *testing.T) {
	e := transcriptEntry{role: "assistant", blocks: []transcriptBlock{
		{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"ls","description":"list files"}`)},
	}}

	got := renderToolRun(e, subagentLinker{})

	// the summary carries the title, so the card's own header is suppressed
	if !strings.Contains(got, "tool-run-single") {
		t.Errorf("renderToolRun = %q, want the single-call class that hides the card header", got)
	}
	// the card's header is still in the markup but suppressed by
	// .tool-run-single, which keeps it out of find-in-page and selection
	// too; TestPageCSSHidesHeaderAndColoursFailureOnSingleCallRuns pins the
	// rule, and the jsdom check confirms it computes to display:none.
	if !strings.Contains(got, `<div class="tool-header">`) {
		t.Errorf("renderToolRun = %q, want the card unchanged apart from the hiding class", got)
	}
}

func TestRenderToolRunKeepsHeadersWhenItHoldsSeveralCalls(t *testing.T) {
	e := transcriptEntry{role: "assistant", blocks: []transcriptBlock{
		{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"ls","description":"first"}`)},
		{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"pwd","description":"second"}`)},
	}}

	got := renderToolRun(e, subagentLinker{})

	// with several cards their headers are the only way to tell them apart
	if strings.Contains(got, "tool-run-single") {
		t.Errorf("renderToolRun(2 calls) = %q, want the headers kept", got)
	}
}

func TestRenderToolRunMovesFailureToTheSummary(t *testing.T) {
	failed := transcriptEntry{role: "assistant", blocks: []transcriptBlock{
		{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"false"}`),
			outcome: &toolOutcome{isError: true, resultContent: []byte(`"boom"`)}},
	}}
	if got := renderToolRun(failed, subagentLinker{}); !strings.Contains(got, "tool-run-error") {
		t.Errorf("renderToolRun(failed) = %q, want the failure marked on the run itself", got)
	}

	ok := transcriptEntry{role: "assistant", blocks: []transcriptBlock{
		{kind: "tool_use", toolName: "Bash", input: []byte(`{"command":"true"}`),
			outcome: &toolOutcome{resultContent: []byte(`"fine"`)}},
	}}
	if got := renderToolRun(ok, subagentLinker{}); strings.Contains(got, "tool-run-error") {
		t.Errorf("renderToolRun(ok) = %q, want no failure marking", got)
	}
}

func TestPageCSSHidesHeaderAndColoursFailureOnSingleCallRuns(t *testing.T) {
	if !strings.Contains(pageCSS, ".tool-run-single .tool-header { display: none; }") {
		t.Error("pageCSS should hide the repeated card header inside a single-call run")
	}
	if !strings.Contains(pageCSS, ".tool-run-error > summary") {
		t.Error("pageCSS should colour a failed run's summary, since its card header is hidden")
	}
}

func TestMessageKindLabelsEscapeTheNameButNotTheIcon(t *testing.T) {
	// Claude's mark is inline SVG, so labels are written as markup; the
	// name beside it still has to go through escaping
	claude := lookupMessageKind("assistant")
	if !strings.Contains(claude.labelHTML(), "<svg") {
		t.Errorf("Claude label = %q, want the inline mark", claude.labelHTML())
	}

	tricky := messageKind{key: "x", icon: "🐰", name: `<script>alert(1)</script>`}
	if strings.Contains(tricky.labelHTML(), "<script>") {
		t.Errorf("labelHTML = %q, want the name escaped", tricky.labelHTML())
	}
}

func TestRenderTranscriptHTMLShowsClaudeMarkAndCuteHuman(t *testing.T) {
	entries := []transcriptEntry{
		{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi"}}},
		{role: "assistant", blocks: []transcriptBlock{{kind: "text", text: "hello"}}},
	}
	got := renderTranscriptHTML(sessionHeaderInfo{sessionID: "s1"}, entries)

	if !strings.Contains(got, "🐰 Human") {
		t.Error("want the Human icon in the page")
	}
	// the mark appears on the card and again in the filter pane
	if n := strings.Count(got, `class="kind-icon"`); n != 2 {
		t.Errorf("got %d Claude marks, want 2 (card + filter row)", n)
	}
	if !strings.Contains(got, "#d97757") {
		t.Error("want the mark drawn in Anthropic's coral")
	}
}

func TestRenderRawJSONButtonCarriesTheSpanOnly(t *testing.T) {
	got := renderRawJSONButton(lineSpan{offset: 1234, length: 56})
	for _, want := range []string{`class="raw-json"`, `data-offset="1234"`, `data-len="56"`} {
		if !strings.Contains(got, want) {
			t.Errorf("renderRawJSONButton = %q, want %q", got, want)
		}
	}

	// a line whose location is unknown gets no control rather than a broken one
	if got := renderRawJSONButton(lineSpan{}); got != "" {
		t.Errorf("renderRawJSONButton(zero) = %q, want nothing", got)
	}
}

func TestRenderedEventsOfferTheirOriginalJSON(t *testing.T) {
	entries := []transcriptEntry{
		{role: "user", blocks: []transcriptBlock{{kind: "text", text: "hi"}}, span: lineSpan{offset: 0, length: 40}},
		{role: "assistant", blocks: []transcriptBlock{{kind: "text", text: "hello"}}, span: lineSpan{offset: 41, length: 60}},
		// a folded tool run offers it from its summary
		{role: "assistant", blocks: []transcriptBlock{{kind: "tool_use", toolName: "Bash"}}, span: lineSpan{offset: 102, length: 70}},
	}
	got := renderMessages(entries, subagentLinker{})

	if n := strings.Count(got, `class="raw-json"`); n != 3 {
		t.Errorf("got %d raw-JSON controls, want one per event", n)
	}
	for _, want := range []string{`data-offset="0"`, `data-offset="41"`, `data-offset="102"`} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered messages missing %q", want)
		}
	}
	// the JSON itself must not be in the page: only where to find it
	if strings.Contains(got, `data-json=`) {
		t.Error("the page should carry the location of a line, not its content")
	}
}
