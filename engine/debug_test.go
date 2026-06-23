package engine

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// debugNode implements DebugInfoer to exercise the override path.
type debugNode struct {
	BaseNode
	hp int
}

func (d *debugNode) DebugInfo() string { return fmt.Sprintf("HP:%d", d.hp) }

func TestDebugLabel(t *testing.T) {
	t.Parallel()

	named := InitNode(&Group{})
	named.SetName("Player")
	assert.Equal(t, fmt.Sprintf("Player ID:%d", named.ID()), debugLabel(named))

	unnamed := InitNode(&Group{})
	assert.Equal(t, fmt.Sprintf("ID:%d", unnamed.ID()), debugLabel(unnamed))

	custom := InitNode(&debugNode{hp: 30})
	custom.SetName("ignored") // DebugInfoer wins over Name+ID
	assert.Equal(t, "HP:30", debugLabel(custom))
}
