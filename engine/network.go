package engine

// snapshotBufferSize is how many recent snapshots SnapshotBuffer retains.
const snapshotBufferSize = 4

// Authority says who is allowed to drive a Synchronizable node's gameplay
// state. On the client, almost everything network-related is Remote: driven
// purely by snapshots from the server, never simulated locally. On the
// server (or in single-player), the simulated nodes are Server.
type Authority int

const (
	AuthorityRemote Authority = iota
	AuthorityServer
)

// Snapshot is the network-serializable subset of a node's state -- never the
// whole node. Deliberately excludes anything that isn't meaningful off-
// machine: no parent pointers (cyclic, meaningless across machines), no
// *ebiten.Image (a GPU handle, not data -- the other side resolves Kind to
// an asset itself), no cached/derived fields like GlobalTransform.
type Snapshot struct {
	Kind string
	Pos  Vector2
	Rot  float64
	// Extra carries free-form numeric gameplay fields (health, ammo, ...)
	// specific to a node type, so concrete types don't need a bespoke wire
	// format each. Still no `any`: these are always plain float64s.
	Extra map[string]float64
	// Strings carries free-form text fields (a display name, ...). Same idea as
	// Extra for the rare non-numeric value; never interpolated -- the latest
	// wins. Keeps the wire fully self-describing so a new synced field is just a
	// new map key, never a codec change.
	Strings map[string]string
}

// Synchronizable is, like Collidable, an optional capability -- most nodes
// (decorative effects, UI, camera) never implement it and never touch the
// network layer at all.
type Synchronizable interface {
	Node
	NetworkSnapshot() Snapshot
	ApplyNetworkSnapshot(Snapshot)
	Authority() Authority
}

// SpawnRegistry maps a Kind tag to a constructor, so a Spawn message coming
// from the server can be turned back into the right concrete Node type --
// the network equivalent of gob.Register for interface decoding.
type SpawnRegistry struct {
	ctors map[string]func() Synchronizable
}

func NewSpawnRegistry() *SpawnRegistry {
	return &SpawnRegistry{ctors: make(map[string]func() Synchronizable)}
}

func (r *SpawnRegistry) Register(kind string, ctor func() Synchronizable) {
	r.ctors[kind] = ctor
}

func (r *SpawnRegistry) Spawn(kind string) (Synchronizable, bool) {
	ctor, ok := r.ctors[kind]
	if !ok {
		return nil, false
	}

	return ctor(), true
}

type timedSnapshot struct {
	receivedAt float64
	snap       Snapshot
}

// SnapshotBuffer holds the last few snapshots received for a single
// networked node. There is no tick history / rollback here on purpose --
// this is the server-authoritative model, so the client never replays its
// own past; it only ever interpolates between the last couple of states it
// was told about.
type SnapshotBuffer struct {
	entries []timedSnapshot
}

func (b *SnapshotBuffer) Push(now float64, s Snapshot) {
	b.entries = append(b.entries, timedSnapshot{receivedAt: now, snap: s})
	if len(b.entries) > snapshotBufferSize {
		b.entries = b.entries[len(b.entries)-snapshotBufferSize:]
	}
}

// Sample returns the snapshot interpolated for renderTime. Callers
// (NetworkInterpolator) pass "now minus a small interpolation delay" so the
// client is always drawing a smooth recent past rather than snapping to
// whatever the latest packet said.
//
// teleportDist is how far Pos may jump between two consecutive snapshots
// before Sample treats it as a teleport (room transition, respawn) rather
// than movement, and snaps straight to the new position instead of lerping
// across the gap. Zero disables the check (always lerp), matching prior
// behaviour.
func (b *SnapshotBuffer) Sample(renderTime, teleportDist float64) (Snapshot, bool) {
	switch len(b.entries) {
	case 0:
		return Snapshot{}, false
	case 1:
		return b.entries[0].snap, true
	}

	for i := range len(b.entries) - 1 {
		a, c := b.entries[i], b.entries[i+1]
		if renderTime >= a.receivedAt && renderTime <= c.receivedAt {
			span := c.receivedAt - a.receivedAt
			if span <= 0 {
				return c.snap, true
			}

			if teleportDist > 0 && a.snap.Pos.Sub(c.snap.Pos).Length() > teleportDist {
				return c.snap, true
			}

			t := (renderTime - a.receivedAt) / span

			return lerpSnapshot(a.snap, c.snap, t), true
		}
	}

	if renderTime < b.entries[0].receivedAt {
		return b.entries[0].snap, true
	}

	return b.entries[len(b.entries)-1].snap, true
}

func lerpSnapshot(a, c Snapshot, t float64) Snapshot {
	out := Snapshot{
		Kind:    c.Kind,
		Pos:     a.Pos.Lerp(c.Pos, t),
		Rot:     a.Rot + (c.Rot-a.Rot)*t,
		Strings: c.Strings,
	}
	if len(c.Extra) > 0 {
		out.Extra = make(map[string]float64, len(c.Extra))
		for k, cv := range c.Extra {
			if av, ok := a.Extra[k]; ok {
				out.Extra[k] = av + (cv-av)*t
			} else {
				out.Extra[k] = cv
			}
		}
	}

	return out
}

// NetworkInterpolator owns a SnapshotBuffer per networked node and applies
// interpolated state once per frame. It never calls a node's own Update for
// gameplay fields -- a Remote node is driven purely by incoming snapshots.
type NetworkInterpolator struct {
	// InterpDelay is how far behind "now" the client deliberately renders,
	// in seconds (e.g. 0.1) -- trades a little extra latency for smoothness.
	InterpDelay float64

	// TeleportDist is the world-unit jump between consecutive snapshots above
	// which a Remote node snaps to the new position instead of interpolating
	// (a room transition, respawn, or any other instant reposition). Zero
	// (the default) disables the check. Game code sets this once after
	// construction to whatever "clearly not a walk" means for its world scale.
	TeleportDist float64

	buffers map[NodeID]*SnapshotBuffer
	nodes   map[NodeID]Synchronizable
}

func NewNetworkInterpolator(delay float64) *NetworkInterpolator {
	return &NetworkInterpolator{
		InterpDelay: delay,
		buffers:     make(map[NodeID]*SnapshotBuffer),
		nodes:       make(map[NodeID]Synchronizable),
	}
}

func (ni *NetworkInterpolator) Register(n Synchronizable) {
	ni.nodes[n.ID()] = n
	ni.buffers[n.ID()] = &SnapshotBuffer{}
}

func (ni *NetworkInterpolator) Unregister(id NodeID) {
	delete(ni.nodes, id)
	delete(ni.buffers, id)
}

// Receive is called by your transport code whenever a snapshot for a node
// arrives from the server.
func (ni *NetworkInterpolator) Receive(id NodeID, now float64, s Snapshot) {
	if buf, ok := ni.buffers[id]; ok {
		buf.Push(now, s)
	}
}

// Step applies interpolated state to every registered Remote node. Called
// once per frame from Engine.Update.
func (ni *NetworkInterpolator) Step(now float64) {
	renderTime := now - ni.InterpDelay
	for id, node := range ni.nodes {
		if node.Authority() != AuthorityRemote {
			continue
		}

		if snap, ok := ni.buffers[id].Sample(renderTime, ni.TeleportDist); ok {
			node.ApplyNetworkSnapshot(snap)
		}
	}
}
