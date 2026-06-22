package main

import (
	"bufio"
	"encoding/json"
	"log"
	"net"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
)

// ClientGame embeds *engine.Engine so Draw and Layout are inherited.
// Update is overridden only to drain incoming network messages before the
// normal engine tick — all game logic lives in LocalPlayer and RemotePlayer.
type ClientGame struct {
	*engine.Engine
	localID     uint64
	localPlayer *LocalPlayer
	remotes     map[uint64]*RemotePlayer
	netToEng    map[uint64]engine.NodeID // server-assigned ID → local engine NodeID
	conn        net.Conn
	inCh        chan Msg
	outCh       chan Msg
}

func runClient(addr string) error {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	eng := engine.NewEngine(640, 480)
	eng.Network = engine.NewNetworkInterpolator(interpDelay)
	eng.Scenes.Goto(engine.NewScene())

	outCh := make(chan Msg, 64)
	g := &ClientGame{
		Engine:   eng,
		remotes:  make(map[uint64]*RemotePlayer),
		netToEng: make(map[uint64]engine.NodeID),
		conn:     c,
		inCh:     make(chan Msg, 256),
		outCh:    outCh,
	}

	// Write goroutine: drains outCh and sends to server asynchronously,
	// so LocalPlayer.Update never blocks on network I/O.
	go func() {
		for msg := range outCh {
			b, err := json.Marshal(msg)
			if err != nil {
				log.Println("marshal:", err)

				continue
			}

			if _, err := g.conn.Write(append(b, '\n')); err != nil {
				return
			}
		}
	}()

	go g.readLoop()

	ebiten.SetWindowSize(640, 480)
	ebiten.SetWindowTitle("network demo — yellow: you (WASD/arrows + drag), blue: others")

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

	return g.Engine.Update()
}

func (g *ClientGame) handleMsg(msg Msg) {
	switch msg.T {
	case "welcome":
		log.Printf("joined as player %d", msg.YourID)
		g.spawnLocal(msg.YourID, engine.Vector2{X: msg.X, Y: msg.Y})

		for _, o := range msg.Others {
			g.spawnRemote(o.ID, engine.Vector2{X: o.X, Y: o.Y})
		}
	case "spawn":
		g.spawnRemote(msg.ID, engine.Vector2{X: msg.X, Y: msg.Y})
	case "despawn":
		if p, ok := g.remotes[msg.ID]; ok {
			g.Network.Unregister(p.ID())
			p.QueueFree()
			delete(g.remotes, msg.ID)
			delete(g.netToEng, msg.ID)
		}
	case "snap":
		if engID, ok := g.netToEng[msg.ID]; ok {
			g.Network.Receive(engID, g.Now(), engine.Snapshot{
				Pos: engine.Vector2{X: msg.X, Y: msg.Y},
			})
		}
	}
}

func (g *ClientGame) spawnLocal(serverID uint64, pos engine.Vector2) {
	p := newLocalPlayer(g.outCh)
	p.Transform().Position = pos
	g.Engine.Scenes.Current().AddChild(p)
	g.localID = serverID
	g.localPlayer = p
	g.netToEng[serverID] = p.ID()
	g.Network.Register(p)
}

func (g *ClientGame) spawnRemote(serverID uint64, pos engine.Vector2) {
	p := newRemotePlayer()
	p.Transform().Position = pos
	g.Engine.Scenes.Current().AddChild(p)
	g.remotes[serverID] = p
	g.netToEng[serverID] = p.ID()
	g.Network.Register(p)
}

func (g *ClientGame) readLoop() {
	sc := bufio.NewScanner(g.conn)
	for sc.Scan() {
		var msg Msg
		if json.Unmarshal(sc.Bytes(), &msg) == nil {
			select {
			case g.inCh <- msg:
			default: // buffer full: drop; game loop is too slow — acceptable for demo
			}
		}
	}
}
