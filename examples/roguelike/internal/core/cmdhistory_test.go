package core

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCmdHistoryAddAndAt(t *testing.T) {
	t.Parallel()

	var h CmdHistory
	h.Add("/kick bob")
	h.Add("/rerun")

	assert.Equal(t, 2, h.Len())
	assert.Equal(t, "/kick bob", h.At(0))
	assert.Equal(t, "/rerun", h.At(1))
	assert.Equal(t, "", h.At(-1))
	assert.Equal(t, "", h.At(2))
}

func TestCmdHistoryIgnoresConsecutiveDups(t *testing.T) {
	t.Parallel()

	var h CmdHistory
	h.Add("/rerun")
	h.Add("/rerun")
	h.Add("/kick bob")
	h.Add("/rerun") // not a dup of the immediately previous line -> kept

	assert.Equal(t, []string{"/rerun", "/kick bob", "/rerun"}, h.lines)
}

func TestCmdHistoryCapKeepsNewest(t *testing.T) {
	t.Parallel()

	var h CmdHistory
	for i := range cmdHistoryMax + 10 {
		h.Add("/c" + strconv.Itoa(i))
	}

	assert.Equal(t, cmdHistoryMax, h.Len())
	assert.Equal(t, "/c10", h.At(0)) // the first 10 were dropped
	assert.Equal(t, "/c"+strconv.Itoa(cmdHistoryMax+9), h.At(cmdHistoryMax-1))
}
