package core

// cmdHistoryMax caps how many past command lines are kept (newest wins).
const cmdHistoryMax = 100

// CmdHistory is a bash-style recall buffer of submitted command lines, oldest
// first. The chat's Up/Down arrows walk it to re-enter a past command. It's held
// per world by the app (single-player world or co-op server), so it survives a
// client rebuilt on reconnect.
// ponytail: plain capped slice, in memory only; a disk Load/Save is the next
// layer, and a bounded ring isn't worth it at this size.
type CmdHistory struct {
	lines []string
}

// Add appends line unless it repeats the most recent entry (bash "ignoredups"),
// then trims to the newest cmdHistoryMax.
func (h *CmdHistory) Add(line string) {
	if n := len(h.lines); n > 0 && h.lines[n-1] == line {
		return
	}

	h.lines = append(h.lines, line)

	if len(h.lines) > cmdHistoryMax {
		h.lines = h.lines[len(h.lines)-cmdHistoryMax:]
	}
}

// Len is how many entries are stored.
func (h *CmdHistory) Len() int { return len(h.lines) }

// At returns the i-th entry (0 = oldest); an out-of-range index returns "".
func (h *CmdHistory) At(i int) string {
	if i < 0 || i >= len(h.lines) {
		return ""
	}

	return h.lines[i]
}
