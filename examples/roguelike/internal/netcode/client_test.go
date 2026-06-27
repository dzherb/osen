package netcode

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/engine"
)

// TestRecentlyDespawnedGuard checks the resurrection guard: a just-despawned
// network id is remembered (so a reordered late snapshot is ignored), while an
// id we never despawned is not.
func TestRecentlyDespawnedGuard(t *testing.T) {
	t.Parallel()

	g := &ClientGame{Engine: engine.NewEngine(1, 1), despawned: map[uint64]float64{}}

	assert.False(t, g.recentlyDespawned(42), "unknown id is not blocked")

	g.rememberDespawn(42)

	assert.True(t, g.recentlyDespawned(42), "a just-despawned id is blocked")
	assert.False(t, g.recentlyDespawned(43), "an unrelated id stays unblocked")
}
