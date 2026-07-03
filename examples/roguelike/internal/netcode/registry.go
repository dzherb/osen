package netcode

import (
	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/enemy"
	"osen/examples/roguelike/internal/pickup"
	"osen/examples/roguelike/internal/player"
)

// ClientRegistry builds the co-op client's SpawnRegistry: the one place mapping
// each networked entity's kind tag to its drawn-only (remote) constructor. The
// kind a node reports in NetworkSnapshot is the only identifier, so the codec and
// server stay kind-agnostic -- adding an entity is a constructor here plus its
// Kind tag, nothing in the transport.
func ClientRegistry() *engine.SpawnRegistry {
	reg := engine.NewSpawnRegistry()

	reg.Register(core.KindPlayer, func() engine.Synchronizable { return player.NewNet(false) })
	reg.Register(core.KindShot, func() engine.Synchronizable { return enemy.NewNetProjectile() })
	reg.Register(
		core.KindBlood,
		func() engine.Synchronizable { return enemy.NewBloodBurst(engine.Vector2{}, 0) },
	)

	for _, k := range enemy.Kinds {
		tag := k.Tag
		reg.Register(tag, func() engine.Synchronizable {
			e, _ := enemy.NewNet(tag)

			return e
		})
	}

	for _, k := range pickup.Kinds {
		tag := k.Tag
		reg.Register(tag, func() engine.Synchronizable {
			it, _ := pickup.NewNet(tag)

			return it
		})
	}

	return reg
}
