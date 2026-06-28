package level

import (
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateLayoutConnected(t *testing.T) {
	t.Parallel()

	cells := generateLayout(roomCount, rand.New(rand.NewSource(1)))

	require.Len(t, cells, roomCount)
	assert.True(t, cells[cell{}], "start room (0,0) must exist")

	// Every room is reachable from the start via 4-neighbour steps (the walk
	// guarantees connectivity; this BFS proves it).
	seen := map[cell]bool{{}: true}
	queue := []cell{{}}

	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]

		for _, d := range directions {
			nb := cell{c.gx + d.dx, c.gy + d.dy}
			if cells[nb] && !seen[nb] {
				seen[nb] = true
				queue = append(queue, nb)
			}
		}
	}

	assert.Len(t, seen, roomCount, "all rooms reachable from the start")
}
