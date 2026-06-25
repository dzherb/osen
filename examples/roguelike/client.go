package main

import (
	"log"
	"net"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/game"
)

// joinRetry is how often the client re-sends a join until a welcome arrives
// (UDP can drop either).
const joinRetry = 100 * time.Millisecond

// ClientGame embeds *engine.Engine (Draw/Layout inherited); Update is overridden
// only to drain incoming messages before the normal tick. Spawning is driven by
// snapshots: an unknown id builds its node from Kind via the SpawnRegistry. The
// local player (known from welcome) is a LocalPlayer that reads input.
type ClientGame struct {
	*engine.Engine

	reg     *engine.SpawnRegistry
	localID uint64
	joined  atomic.Bool
	spawned map[uint64]engine.Node
	local   *LocalPlayer
	conn    net.Conn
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

	eng := engine.NewEngine(game.ViewW, game.ViewH)
	eng.Network = engine.NewNetworkInterpolator(interpDelay)
	eng.Camera = engine.NewCamera(game.ViewW, game.ViewH)

	scene := engine.NewScene()
	scene.AddChild(game.NewStartRoom())
	eng.Scenes.Goto(scene)

	reg := engine.NewSpawnRegistry()
	reg.Register(kindPlayer, newRemotePlayer)

	bindGameplay()

	g := &ClientGame{
		Engine:  eng,
		reg:     reg,
		spawned: make(map[uint64]engine.Node),
		conn:    conn,
		inCh:    make(chan Msg, 256),
		outCh:   make(chan Msg, 64),
	}

	go g.writeLoop()
	go g.readLoop()

	// Run the ClientGame (its Update drains messages first), not the embedded
	// Engine, which would bypass that override.
	ebiten.SetWindowSize(game.ViewW, game.ViewH)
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

	if err := g.Engine.Update(); err != nil {
		return err
	}

	g.followCamera()

	return nil
}

// followCamera centers the view on the local player, clamped to the room.
func (g *ClientGame) followCamera() {
	if g.local == nil {
		return
	}

	halfX, halfY := float64(game.ViewW)/2, float64(game.ViewH)/2
	pos := g.local.Transform().Position

	g.Camera.Position = engine.Vector2{
		X: clamp(pos.X, halfX, game.RoomW-halfX),
		Y: clamp(pos.Y, halfY, game.RoomH-halfY),
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}

	if v > hi {
		return hi
	}

	return v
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
		g.spawnLocal(msg.YourID, engine.Vector2{X: msg.X, Y: msg.Y})
	case msgSnap:
		if g.joined.Load() { // ignore until we know our own id
			g.applySnapshot(msg)
		}
	case msgDespawn:
		g.despawn(msg.ID)
	}
}

func (g *ClientGame) applySnapshot(msg Msg) {
	node, ok := g.spawned[msg.ID]
	if !ok {
		node, ok = g.spawnRemote(msg.ID, msg.Kind, engine.Vector2{X: msg.X, Y: msg.Y})
		if !ok {
			return
		}
	}

	pos := engine.Vector2{X: msg.X, Y: msg.Y}
	g.Network.Receive(node.ID(), g.Now(), engine.Snapshot{Pos: pos})

	if lp, ok := node.(*LocalPlayer); ok {
		lp.reconcile(pos, msg.Ack)
	}
}

func (g *ClientGame) spawnLocal(serverID uint64, pos engine.Vector2) {
	p := newLocalPlayer(g.outCh)
	p.Transform().Position = pos
	p.predict.Seed(pos)
	g.Scenes.Current().AddChild(p)
	g.spawned[serverID] = p
	g.local = p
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
