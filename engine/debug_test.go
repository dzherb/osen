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

func TestDefaultDebugLabel(t *testing.T) {
	t.Parallel()

	named := InitNode(&Group{})
	named.SetName("Player")
	assert.Equal(t, fmt.Sprintf("Player ID:%d", named.ID()), DefaultDebugLabel(named))

	unnamed := InitNode(&Group{})
	assert.Equal(t, fmt.Sprintf("ID:%d", unnamed.ID()), DefaultDebugLabel(unnamed))

	custom := InitNode(&debugNode{hp: 30})
	custom.SetName("ignored") // DebugInfoer wins over Name+ID
	assert.Equal(t, "HP:30", DefaultDebugLabel(custom))
}

// A game can replace DebugLabel to extend the default for every node.
func TestDebugLabelOverride(t *testing.T) {
	t.Parallel()

	orig := DebugLabel

	defer func() { DebugLabel = orig }()

	DebugLabel = func(n Node) string {
		return DefaultDebugLabel(n) + fmt.Sprintf(" net:%d", n.NetworkID())
	}

	n := InitNode(&Group{})
	n.SetName("X")
	assert.Equal(t, fmt.Sprintf("X ID:%d net:%d", n.ID(), n.NetworkID()), DebugLabel(n))
}
