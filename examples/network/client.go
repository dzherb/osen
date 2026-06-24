package main

import (
	"log"
	"net"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// joinRetry is how often the client re-sends a join until it gets a welcome.
// UDP can drop the welcome (or the join), so we keep asking until we learn our
// own node id.
const joinRetry = 100 * time.Millisecond

// ClientGame embeds *engine.Engine so Draw and Layout are inherited. Update is
// overridden only to drain incoming messages before the normal engine tick —
// all gameplay lives in the node types.
//
// Spawning is driven entirely by snapshots: the first time a snapshot arrives
// for an unknown id, the matching node is built from its Kind via the engine's
// SpawnRegistry. The only special case is the local player (known from the
// welcome message), which is a LocalPlayer that reads input rather than a
// passive RemotePlayer.
type ClientGame struct {
	*engine.Engine
	reg     *engine.SpawnRegistry
	localID uint64      // our own node id (Update goroutine only)
	joined  atomic.Bool // set once welcome arrives; read by writeLoop
	spawned map[uint64]engine.Node
	conn    net.Conn
	cond    *Conditioner
	inCh    chan Msg
	outCh   chan Msg
}

func runClient(addr string) error {
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}

	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return err
	}

	eng := engine.NewEngine(screenW, screenH)
	eng.Network = engine.NewNetworkInterpolator(interpDelay)
	eng.Scenes.Goto(engine.NewScene())

	reg := engine.NewSpawnRegistry()
	reg.Register(kindPlayer, newRemotePlayer)
	reg.Register(kindCrate, newClientCrate)

	inCh := make(chan Msg, 256)
	g := &ClientGame{
		Engine:  eng,
		reg:     reg,
		spawned: make(map[uint64]engine.Node),
		conn:    conn,
		cond:    newConditioner(inCh),
		inCh:    inCh,
		outCh:   make(chan Msg, 64),
	}

	// HUD goes in Persistent (global UI) and is bumped above the scene so it
	// draws on top; Root sorts its children ascending by z-index.
	eng.Scenes.Persistent.SetZIndex(1)
	eng.Scenes.Persistent.AddChild(newNetHUD(eng, g.cond))

	bindInput()

	go g.writeLoop()
	go g.readLoop()

	ebiten.SetWindowSize(screenW, screenH)
	ebiten.SetWindowTitle("osen network demo — see on-screen controls")

	return ebiten.RunGame(g)
}

// Input actions, the same InputMap indirection the showcase uses: gameplay asks
// for an intent ("move_left", "grab") instead of a device key, so rebinding
// touches only here. Bound on the client only — the server reads input off the
// wire, not the keyboard.
const (
	actionLeft  = "move_left"
	actionRight = "move_right"
	actionUp    = "move_up"
	actionDown  = "move_down"
	actionGrab  = "grab"
)

func bindInput() {
	engine.Bind(actionLeft, engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowLeft, ebiten.KeyA}})
	engine.Bind(actionRight, engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowRight, ebiten.KeyD}})
	engine.Bind(actionUp, engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowUp, ebiten.KeyW}})
	engine.Bind(actionDown, engine.Binding{Keys: []ebiten.Key{ebiten.KeyArrowDown, ebiten.KeyS}})
	engine.Bind(
		actionGrab,
		engine.Binding{MouseButtons: []ebiten.MouseButton{ebiten.MouseButtonLeft}},
	)
}

func (g *ClientGame) Update() error {
drain:
	for {
		select {
		case msg := <-g.inCh:
			g.handleMsg(msg)
		default:
			break drain
		}
	}

	return g.Engine.Update()
}

func (g *ClientGame) handleMsg(msg Msg) {
	switch msg.T {
	case msgTypeWelcome:
		if g.joined.Load() {
			return // already joined; a duplicate welcome from a retry
		}

		log.Printf("joined as player %d", msg.YourID)
		g.localID = msg.YourID
		g.joined.Store(true)
		g.spawnLocal(msg.YourID, engine.Vector2{X: msg.X, Y: msg.Y})
	case msgTypeSnap:
		// Ignore snapshots until we know our own id, or the local player's
		// snapshot would wrongly spawn as a passive RemotePlayer.
		if g.joined.Load() {
			g.applySnapshot(msg)
		}
	case msgTypeDespawn:
		g.despawn(msg.ID)
	}
}

// applySnapshot feeds an interpolation sample, lazily spawning the node from
// its Kind the first time an unknown id appears.
func (g *ClientGame) applySnapshot(msg Msg) {
	node, ok := g.spawned[msg.ID]
	if !ok {
		node, ok = g.spawnRemote(msg.ID, msg.Kind, engine.Vector2{X: msg.X, Y: msg.Y})
		if !ok {
			return
		}
	}

	pos := engine.Vector2{X: msg.X, Y: msg.Y}
	// Per-kind extras ride through here: crates read vx/vy to dead-reckon, remote
	// players read ping to display it. Unused keys are just 0. The interpolator
	// smooths Extra the same way it smooths position.
	g.Network.Receive(node.ID(), g.Now(), engine.Snapshot{
		Pos:   pos,
		Extra: map[string]float64{"vx": msg.VX, "vy": msg.VY, "ping": msg.Ping},
	})

	// The interpolator drives the solid square (rendered a touch behind); the
	// local player additionally reconciles its prediction against this confirmed
	// position and the input seq the server acked in it.
	if lp, ok := node.(*LocalPlayer); ok {
		lp.reconcile(pos, msg.Ack)
	}
}

func (g *ClientGame) spawnLocal(serverID uint64, pos engine.Vector2) {
	p := newLocalPlayer(g.outCh)
	p.Transform().Position = pos
	p.predict.Seed(pos)
	p.confirmed = pos
	g.Scenes.Current().AddChild(p)
	g.spawned[serverID] = p
	g.Network.Register(p)
}

func (g *ClientGame) spawnRemote(
	serverID uint64,
	kind string,
	pos engine.Vector2,
) (engine.Node, bool) {
	sync, ok := g.reg.Spawn(kind)
	if !ok {
		log.Println("unknown entity kind:", kind)

		return nil, false
	}

	sync.Transform().Position = pos
	g.Scenes.Current().AddChild(sync)
	g.spawned[serverID] = sync
	g.Network.Register(sync)

	return sync, true
}

func (g *ClientGame) despawn(serverID uint64) {
	node, ok := g.spawned[serverID]
	if !ok {
		return
	}

	g.Network.Unregister(node.ID())
	node.QueueFree()
	delete(g.spawned, serverID)
}

// writeLoop sends inputs once joined, and re-sends a join until then. Each
// datagram is one frame; LocalPlayer.Update never blocks on network I/O because
// it only pushes to outCh.
func (g *ClientGame) writeLoop() {
	join := time.NewTicker(joinRetry)
	defer join.Stop()

	for {
		select {
		case msg, ok := <-g.outCh:
			if !ok {
				return
			}

			_, _ = g.conn.Write(encodeFrame([]Msg{msg}))
		case <-join.C:
			if !g.joined.Load() {
				_, _ = g.conn.Write(encodeFrame([]Msg{{T: msgTypeJoin}}))
			}
		}
	}
}

// readLoop decodes server datagrams (each a frame: a batch of messages). A
// snapshot frame is one tick's worth, subject as a unit to the simulated
// latency/loss (it's one packet, so its messages share fate); control frames are
// delivered reliably so the demo can't get stuck.
func (g *ClientGame) readLoop() {
	buf := make([]byte, 2048)

	for {
		n, err := g.conn.Read(buf)
		if err != nil {
			return
		}

		frame, err := decodeFrame(buf[:n])
		if err != nil {
			continue
		}

		if len(frame) > 0 && frame[0].T == msgTypeSnap {
			g.cond.deliver(frame)

			continue
		}

		for _, m := range frame {
			g.cond.send(m)
		}
	}
}
