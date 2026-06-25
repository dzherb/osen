package netcode

import (
	"log"
	"net"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
	"osen/examples/roguelike/internal/world"
)

// joinRetry is how often the client re-sends a join until a welcome arrives (UDP
// can drop either).
const joinRetry = 100 * time.Millisecond

// ClientGame embeds *engine.Engine (Draw/Layout inherited); Update is overridden
// to drain incoming messages and step the predicted local player before the
// normal tick. Spawning is driven by snapshots: an unknown id builds its node
// from Kind via the SpawnRegistry. The local player (known from the welcome) is
// predicted and reconciled; everything else is interpolated.
type ClientGame struct {
	*engine.Engine

	reg     *engine.SpawnRegistry
	localID uint64
	joined  atomic.Bool
	spawned map[uint64]engine.Node
	local   *player.Player
	predict inputPredictor
	log     *world.GameLog   // server log lines (joins/deaths) render here
	menu    *world.PauseMenu // gameplay input is blocked while it's open
	conn    net.Conn
	inCh    chan Msg
	outCh   chan Msg
}

// RunClient connects to a co-op server at addr and runs the ebiten client
// (blocks). Key bindings are expected to be set by the caller.
func RunClient(addr string) error {
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}

	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return err
	}

	eng := engine.NewEngine(world.ViewW, world.ViewH)
	eng.Network = engine.NewNetworkInterpolator(interpDelay)
	eng.Camera = engine.NewCamera(world.ViewW, world.ViewH)
	eng.Scenes.Goto(engine.NewScene()) // empty until the welcome builds the floor

	// Same pause menu + F3 debug as single-player, but pausable=false: a client
	// can't freeze the authoritative server, so the menu opens for settings/exit
	// without stopping the game. Restart is a no-op in co-op (the server owns the
	// world); wire a reconnect if it's ever wanted.
	menu := world.NewPauseMenu(eng, false, func() {})

	// Both overlays live in Persistent: the menu spans scenes, and the game log
	// must persist across floors *and* exist before the welcome (the server sends
	// the "joined" line before the welcome, so a per-floor log would miss it).
	gameLog := world.NewGameLog()

	eng.Scenes.Persistent.SetZIndex(1000)
	eng.Scenes.Persistent.AddChild(menu)
	eng.Scenes.Persistent.AddChild(gameLog)

	g := &ClientGame{
		Engine:  eng,
		reg:     ClientRegistry(),
		spawned: make(map[uint64]engine.Node),
		predict: newInputPredictor(stepPlayer),
		log:     gameLog,
		menu:    menu,
		conn:    conn,
		inCh:    make(chan Msg, 256),
		outCh:   make(chan Msg, 64),
	}

	go g.writeLoop()
	go g.readLoop()

	// Run the ClientGame (its Update drains messages first), not the embedded
	// Engine, which would bypass that override.
	ebiten.SetWindowSize(world.ViewW, world.ViewH)
	ebiten.SetWindowTitle("osen roguelike — co-op client")

	return ebiten.RunGame(g)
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

	// Predict + send local input before the sim, so the camera rig and collision
	// see this frame's position.
	g.stepLocal(1.0 / float64(ebiten.TPS()))

	return g.Engine.Update()
}

// stepLocal reads input, advances the prediction, moves the local player, and
// ships the command to the server.
func (g *ClientGame) stepLocal(dt float64) {
	if g.local == nil {
		return
	}

	// While the menu is open, block gameplay input (SP gets this for free via
	// Engine.Paused; co-op doesn't pause). Still push a zero command and send it,
	// so prediction stays continuous and the input keepalive keeps the connection
	// alive.
	var dx, dy float64

	attack := false

	// A corpse takes no input: gating it here freezes the prediction at the death
	// spot instead of letting a held key keep dead-reckoning the body away from
	// the server's frozen position.
	if !g.menu.IsOpen() && !g.local.IsDead() {
		dx, dy = player.MoveAxes()
		attack = engine.IsActionJustPressed("attack")
	}

	cmd := g.predict.Push(command{dx: dx, dy: dy, dt: dt})
	g.local.Transform().Position = g.predict.Position()

	// Swing locally for an immediate, body-following visual (server still does
	// the real hit). Same rule as single-player, run on the client.
	g.local.ClientControl(core.Normalize(engine.Vector2{X: dx, Y: dy}), attack, dt)

	select {
	case g.outCh <- Msg{T: msgInput, Seq: cmd.seq, DX: cmd.dx, DY: cmd.dy, Attack: attack}:
	default: // write goroutine busy; drop this frame's input rather than stall
	}
}

func (g *ClientGame) handleMsg(msg Msg) {
	switch msg.T {
	case msgWelcome:
		if g.joined.Load() {
			return // duplicate welcome from a retry
		}

		log.Printf("joined as player %d", msg.YourID)
		g.localID = msg.YourID
		g.joined.Store(true)
		g.buildWorld(msg.Seed, engine.Vector2{X: msg.X, Y: msg.Y})
	case msgSnap:
		if g.joined.Load() { // ignore until we know our own id
			g.applySnapshot(msg)
		}
	case msgDespawn:
		g.despawn(msg.ID)
	case msgLog:
		// g.log is a Persistent overlay built at startup, so a log line that
		// arrives before the welcome (e.g. your own "joined") still renders.
		g.log.Push(msg.Text, core.LogKind(msg.LogKind))
	}
}

// buildWorld lays out the floor from the server's seed and spawns the local
// player into it, all on the welcome.
func (g *ClientGame) buildWorld(seed int64, spawn engine.Vector2) {
	g.local = player.NewNet(true)

	scene := world.BuildClientFloor(seed, g.Camera, g.local)
	g.local.Transform().Position = spawn
	g.predict.Seed(spawn)

	g.Scenes.Goto(scene)
	g.spawned[g.localID] = g.local
}

func (g *ClientGame) applySnapshot(msg Msg) {
	if msg.ID == g.localID {
		g.reconcileLocal(msg)

		return
	}

	node, ok := g.spawned[msg.ID]
	if !ok {
		node, ok = g.spawnRemote(msg)
		if !ok {
			return
		}
	}

	g.Network.Receive(node.ID(), g.Now(), engine.Snapshot{
		Pos:   engine.Vector2{X: msg.X, Y: msg.Y},
		Extra: map[string]float64{"state": float64(msg.State), "hp": float64(msg.HP)},
	})

	// Teammate-only: apply the synced name (shown overhead) and spawn the visual
	// swing on the attack-counter edge (read from the raw snapshot, not the
	// interpolator, so the discrete pulse isn't smoothed).
	if p, ok := node.(*player.Player); ok {
		p.SetUsername(msg.Name)
		p.ClientApplySwing(msg.Atk, engine.Vector2{X: msg.FX, Y: msg.FY})
	}
}

// reconcileLocal corrects the predicted local player against the authoritative
// snapshot and syncs its HP/i-frame state for the HUD and blink.
func (g *ClientGame) reconcileLocal(msg Msg) {
	if g.local == nil {
		return
	}

	g.predict.Reconcile(engine.Vector2{X: msg.X, Y: msg.Y}, msg.Ack)
	g.local.Transform().Position = g.predict.Position()
	g.local.ApplyNetHealth(msg.HP, msg.State != 0)
}

func (g *ClientGame) spawnRemote(msg Msg) (engine.Node, bool) {
	sync, ok := g.reg.Spawn(msg.Kind)
	if !ok {
		log.Println("unknown entity kind:", msg.Kind)

		return nil, false
	}

	sync.Transform().Position = engine.Vector2{X: msg.X, Y: msg.Y}
	g.Scenes.Current().AddChild(sync)
	g.spawned[msg.ID] = sync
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

// writeLoop sends inputs once joined, re-sending a join until then.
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
				_, _ = g.conn.Write(encodeFrame([]Msg{{T: msgJoin}}))
			}
		}
	}
}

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

		for _, m := range frame {
			select {
			case g.inCh <- m:
			default: // Update goroutine behind; drop rather than block the reader
			}
		}
	}
}
