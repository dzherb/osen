package game

import "osen/engine"

// ClientRegistry builds the co-op client's SpawnRegistry: the one place mapping
// each networked entity's kind tag to its drawn-only (AuthorityRemote)
// constructor. The kind a node reports in NetworkSnapshot is the only
// identifier, so the codec and server stay kind-agnostic -- adding an entity is
// a constructor here plus its Kind tag, nothing in the transport.
func ClientRegistry() *engine.SpawnRegistry {
	reg := engine.NewSpawnRegistry()

	reg.Register(KindPlayer, func() engine.Synchronizable { return NewNetPlayer(false) })
	reg.Register(KindShot, func() engine.Synchronizable { return NewNetProjectile() })

	for _, k := range []string{KindChaser, KindDasher, KindShooter} {
		reg.Register(k, func() engine.Synchronizable {
			e, _ := NewNetEnemy(k)

			return e
		})
	}

	return reg
}
