package ccr

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// incrementalSearch is the "/" filter shared by the session list and the
// jsonl index. While a query is set the list shows only the rows matching
// it; while it is being typed the prompt takes the keys.
//
// Typing and filtering are separate: Enter stops typing but keeps the
// filter, so the list can be moved through and acted on with the ordinary
// keys while it is still narrowed. Esc drops the query altogether.
type incrementalSearch struct {
	typing bool
	query  string

	// matches are the rows the query leaves showing, as rows last computed
	// them for matchedQuery.
	matches      []int
	matchedQuery string
}

// begin opens the prompt on a fresh query.
func (s *incrementalSearch) begin() {
	*s = incrementalSearch{typing: true}
}

// clear drops the query and closes the prompt.
func (s *incrementalSearch) clear() {
	*s = incrementalSearch{}
}

// rows returns the indices of the rows (out of n, row i reading at(i))
// that match the query: all of them when there is none. The answer is
// kept until the query changes, and a query that only grew (one more
// character typed) is checked against the rows the shorter one left,
// rather than against every row again.
func (s *incrementalSearch) rows(n int, at func(int) string) []int {
	if s.matches != nil && s.matchedQuery == s.query {
		return s.matches
	}
	needle := strings.ToLower(s.query)
	var candidates []int
	if s.matches != nil && strings.Contains(needle, strings.ToLower(s.matchedQuery)) {
		candidates = s.matches
	}
	s.matches, s.matchedQuery = filterRows(n, candidates, at, needle), s.query
	return s.matches
}

// filtering reports whether the list is narrowed to the query.
func (s incrementalSearch) filtering() bool { return s.query != "" }

// showsPrompt reports whether the prompt line belongs on screen: while it
// is being typed, and afterwards to say the list is still filtered.
func (s incrementalSearch) showsPrompt() bool { return s.typing || s.filtering() }

// prompt is the line shown while searching or filtering.
func (s incrementalSearch) prompt(matched, total int) string {
	if !s.showsPrompt() {
		return ""
	}
	line := "/" + s.query
	if !s.typing {
		line += " ⏎"
	}
	switch {
	case !s.filtering():
	case matched == 0:
		line += "   (no match, esc to clear)"
	default:
		line += "   " + strconv.Itoa(matched) + "/" + strconv.Itoa(total) + "   (esc to clear)"
	}
	return line
}

// key applies one keypress to the search. changed says the query moved, so
// the caller has to rebuild its filtered rows; handled says the search took
// the key, and the caller should not also treat it as a command.
//
// text carries the printable characters of the keypress, which is how the
// query is typed. Keys that type nothing — the arrows, page keys — are left
// unhandled so they still move the cursor through the filtered list.
func (s *incrementalSearch) key(key, text string) (changed, handled bool) {
	if !s.typing {
		return false, false
	}
	switch key {
	case "esc", "ctrl+c":
		had := s.filtering()
		s.clear()
		return had, true
	case "enter":
		// keep the filter, hand the keys back to the list
		s.typing = false
		return false, true
	case "backspace":
		if q := []rune(s.query); len(q) > 0 {
			s.query = string(q[:len(q)-1])
			return true, true
		}
		return false, true
	}
	if text != "" {
		s.query += text
		return true, true
	}
	return false, false
}

// filterRows returns the rows containing needle (lower case), ignoring
// case: out of candidates when it is not nil, otherwise out of all n.
func filterRows(n int, candidates []int, at func(int) string, needle string) []int {
	if candidates == nil {
		candidates = make([]int, n)
		for i := range candidates {
			candidates[i] = i
		}
		if needle == "" {
			return candidates
		}
	}
	matches := make([]int, 0, len(candidates))
	for _, i := range candidates {
		if containsFold(at(i), needle) {
			matches = append(matches, i)
		}
	}
	return matches
}

// containsFold reports whether s contains needle, which is lower case,
// ignoring case. An ASCII needle (what is almost always typed) is looked
// for without lower-casing a copy of s, which for the jsonl viewer would
// mean copying the whole file on every keystroke.
func containsFold(s, needle string) bool {
	if needle == "" {
		return true
	}
	for i := 0; i < len(needle); i++ {
		if needle[i] >= utf8.RuneSelf {
			return strings.Contains(strings.ToLower(s), needle)
		}
	}
	first, firstUpper := needle[0], upperASCII(needle[0])
	for i := 0; i+len(needle) <= len(s); i++ {
		if c := s[i]; c != first && c != firstUpper {
			continue
		}
		j := 1
		for j < len(needle) && lowerASCII(s[i+j]) == needle[j] {
			j++
		}
		if j == len(needle) {
			return true
		}
	}
	return false
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func upperASCII(c byte) byte {
	if 'a' <= c && c <= 'z' {
		return c - ('a' - 'A')
	}
	return c
}
