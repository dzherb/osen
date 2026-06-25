package core

// State drives an entity while it is active. Update runs every frame and returns
// the state to run next: return the receiver to stay, or another state to switch
// (the new state's Enter runs once on the switch).
//
// States are meant to be stateless, comparable singletons -- per-entity data
// (timers, target, wander direction) lives on the owner T, not on the state --
// which keeps the != comparison in Machine.Tick cheap and panic-free.
type State[T any] interface {
	Enter(owner T)
	Update(owner T, dt float64) State[T]
}

// Machine is an embeddable mixin (like Health / engine.CollisionState) holding
// the current State for an owner of type T. Embed it, call Start once (e.g. in
// the constructor), then Tick from the owner's Update.
//
//	type Enemy struct { ...; fsm Machine[*Enemy] }
//	e.fsm.Start(e, stateEnemyIdle)
//	func (e *Enemy) Update(dt float64) { e.fsm.Tick(e, dt) }
type Machine[T any] struct {
	current State[T]
}

func (m *Machine[T]) Start(owner T, s State[T]) {
	m.current = s
	s.Enter(owner)
}

func (m *Machine[T]) Tick(owner T, dt float64) {
	if m.current == nil {
		return
	}

	if next := m.current.Update(owner, dt); next != m.current {
		m.current = next
		next.Enter(owner)
	}
}

// Current returns the active state (nil before Start), for debug overlays or
// state-dependent queries.
func (m *Machine[T]) Current() State[T] { return m.current }
