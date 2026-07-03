// Package world is the top-level container -- a save, held in memory for now. It
// owns the heroes (persistent player profiles, keyed by their stable PlayerIdentity)
// and will own the active reality (city or forest level) as those land.
// ponytail: RAM only; a Load/Save to disk is the next layer, not built yet.
package world

import (
	"strings"
	"sync"

	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// MaxNameLen caps a chosen hero name (also bounds an untrusted name off the wire).
const MaxNameLen = 16

// Hero is a player's persistent profile: who the character is across runs,
// deaths and reconnects. Tiny for now (id + name); the appearance constructor and
// meta-progression hang here later.
type Hero struct {
	ID   core.PlayerIdentity
	Name string
}

// World is one save: a name plus its heroes. The active level (city or forest)
// will be owned here too once realities exist.
type World struct {
	// ID is the world's stable identity, minted at creation and (once worlds
	// persist) saved with it. It outlives renames and the SP->host handoff, so it's
	// the key for anything bound to the world -- e.g. the client's command history.
	ID   core.WorldIdentity
	Name string

	// CommandsEnabled gates slash-commands for this world (default on). A future
	// server can turn it off; a command then gets a private "disabled" notice
	// instead of running. ponytail: a single bool for now -- per-command or
	// per-role permissions can grow from here when a world needs them.
	CommandsEnabled bool

	mu     sync.Mutex // HeroFor runs on the server's read-loop goroutine
	heroes map[core.PlayerIdentity]*Hero
}

func NewWorld(name string) *World {
	return &World{
		ID:              core.NewWorldIdentity(),
		Name:            name,
		CommandsEnabled: true,
		heroes:          map[core.PlayerIdentity]*Hero{},
	}
}

// HeroFor returns the hero for id and whether it was created just now (a fresh
// hero -- the player is entering this world for the first time). A new hero's
// Name is filled by AdoptHero from the spawned player.
func (w *World) HeroFor(id core.PlayerIdentity) (*Hero, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	h := w.heroes[id]
	if h == nil {
		h = &Hero{ID: id}
		w.heroes[id] = h

		return h, true
	}

	return h, false
}

// AdoptHero links a freshly spawned player to its hero and reports whether the
// hero is new. A new hero is left nameless -- the player is prompted to create
// one on connect (NameHero commits it), so no throwaway name leaks to teammates
// or the log. A returning hero restores its saved name onto the player.
func AdoptHero(w *World, id core.PlayerIdentity, p *player.Player) bool {
	h, isNew := w.HeroFor(id)
	if isNew {
		p.SetUsername("") // drop New()'s random default until the player picks one
	} else {
		p.SetUsername(h.Name)
	}

	p.SetIdentity(id)

	return isNew
}

// NameHero commits the name the player chose for their hero: it saves it on the
// hero (so it sticks across reconnects) and applies it to the live player (so the
// next snapshot carries it to teammates). An empty/whitespace name falls back to a
// random one, so a hero is never left nameless. Names are unique across the world
// (including offline heroes): a chosen name already held by another hero is
// refused, and ok is false with an empty return so the caller can re-prompt.
func NameHero(w *World, id core.PlayerIdentity, p *player.Player, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if len(name) > MaxNameLen {
		name = name[:MaxNameLen]
	}

	// ponytail: the empty->random fallback can (rarely) draw a taken name and get
	// refused like any collision; NameEntry blocks empty submits, so only a
	// hand-rolled client reaches it.
	if name == "" {
		name = player.RandomUsername()
	}

	if !w.claimName(id, name) {
		return "", false
	}

	p.SetUsername(name)

	return name, true
}

// claimName commits name onto id's hero, but only if no other hero already holds
// it (case-insensitive). The check and the write share one lock so two joiners
// racing on the same name can't both win.
func (w *World) claimName(pid core.PlayerIdentity, name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	for hid, h := range w.heroes {
		if hid != pid && core.SameName(h.Name, name) {
			return false
		}
	}

	h := w.heroes[pid]
	if h == nil {
		h = &Hero{ID: pid}
		w.heroes[pid] = h
	}

	h.Name = name

	return true
}
