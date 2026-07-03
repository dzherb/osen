package world

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// TestMain runs the package headless, so player.New() builds without ebiten.
func TestMain(m *testing.M) {
	core.Headless = true

	os.Exit(m.Run())
}

func TestHeroFor(t *testing.T) {
	t.Parallel()

	w := NewWorld("save")

	h, isNew := w.HeroFor("abc")
	assert.Equal(t, core.PlayerIdentity("abc"), h.ID)
	assert.True(t, isNew, "first sight of an id is new")

	again, isNew := w.HeroFor("abc")
	assert.Same(t, h, again, "same id returns the same hero")
	assert.False(t, isNew, "second sight is not new")

	other, isNew := w.HeroFor("xyz")
	assert.NotSame(t, h, other, "a new id makes a new hero")
	assert.True(t, isNew)
}

func TestAdoptHero(t *testing.T) { //nolint:paralleltest // relies on global core.Headless
	w := NewWorld("save")

	// First sight: nameless (no random leak), reported new, linked.
	p1 := player.New()
	assert.True(t, AdoptHero(w, "id1", p1))
	assert.Empty(t, p1.Username(), "a new hero is nameless until NameHero")
	assert.Equal(t, core.PlayerIdentity("id1"), p1.Identity())

	NameHero(w, "id1", p1, "Zara")

	// Return: a new player for the same id restores the saved name; not new.
	p2 := player.New()
	assert.False(t, AdoptHero(w, "id1", p2))
	assert.Equal(t, "Zara", p2.Username(), "returning hero restores its name")
}

func TestNameHero(t *testing.T) { //nolint:paralleltest // relies on global core.Headless
	w := NewWorld("save")
	p := player.New()
	AdoptHero(w, "id1", p)

	// A chosen name is saved on the hero and applied to the player.
	name, ok := NameHero(w, "id1", p, "  Zara  ")
	assert.True(t, ok)
	assert.Equal(t, "Zara", name)

	h, _ := w.HeroFor("id1")
	assert.Equal(t, "Zara", h.Name)
	assert.Equal(t, "Zara", p.Username())

	// Empty falls back to a non-empty random name.
	name, ok = NameHero(w, "id1", p, "   ")
	assert.True(t, ok)
	assert.NotEmpty(t, name)

	// Over-long names are clamped.
	name, ok = NameHero(w, "id1", p, "ThisNameIsWayTooLongToFit")
	assert.True(t, ok)
	assert.Len(t, name, MaxNameLen)
}

// TestNameHeroUnique covers the collision rule: a name held by another hero is
// refused (even case-insensitively, and even while that hero is offline), but
// re-picking your own current name still succeeds.
func TestNameHeroUnique(t *testing.T) { //nolint:paralleltest // relies on global core.Headless
	w := NewWorld("save")

	p1 := player.New()
	AdoptHero(w, "id1", p1)
	_, ok := NameHero(w, "id1", p1, "Zara")
	assert.True(t, ok)

	// id1 never connected a live player again, but the hero (and its name) persist:
	// id2 can't take "Zara", nor a case variant of it.
	p2 := player.New()
	AdoptHero(w, "id2", p2)

	_, ok = NameHero(w, "id2", p2, "Zara")
	assert.False(t, ok, "a name held by another hero is refused")

	_, ok = NameHero(w, "id2", p2, "zara")
	assert.False(t, ok, "collision is case-insensitive")

	assert.Empty(t, p2.Username(), "a refused name leaves the player nameless")

	// id2 can take a free name.
	_, ok = NameHero(w, "id2", p2, "Bryn")
	assert.True(t, ok)

	// Re-confirming your own current name is not a self-collision.
	_, ok = NameHero(w, "id1", p1, "Zara")
	assert.True(t, ok, "re-picking your own name is allowed")
}
