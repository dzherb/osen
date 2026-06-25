package netcode

import (
	"fmt"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
	"osen/examples/roguelike/internal/world"
)

// clientTimeout drops a peer whose datagrams stop arriving. Inputs double as
// keepalives, so this only fires on a real disconnect.
const clientTimeout = 5 * time.Second

// netInput is the latest movement/attack intent a client sent, written by the
// read loop and read by the sim goroutine. Attack is latched until a tick
// consumes it, so an attack press that arrives between ticks can't be clobbered
// by a later movement-only datagram.
type netInput struct {
	mu     sync.Mutex
	dx, dy float64
	attack bool
	seq    uint64
}

func (n *netInput) set(m Msg) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.dx, n.dy, n.seq = m.DX, m.DY, m.Seq
	if m.Attack {
		n.attack = true
	}
}

func (n *netInput) read() (engine.Vector2, bool, uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()

	a := n.attack
	n.attack = false

	return engine.Vector2{X: n.dx, Y: n.dy}, a, n.seq
}

// udpClient is one peer, keyed by its UDP address.
type udpClient struct {
	addr     *net.UDPAddr
	player   *player.Player
	input    *netInput
	lastSeen atomic.Int64 // unix nanos; read-loop writes, gameLoop reads
	dead     bool         // death already announced to the log (gameLoop only)
}

// Server runs the floor headless over one UDP socket: a read loop demultiplexes
// datagrams by source address, the gameLoop ticks Simulate and broadcasts. The
// game itself (players, enemies, rooms, projectiles) is the real gameplay
// package -- the server is authoritative and owns no per-object logic, it only
// routes input, ticks, and broadcasts every server-owned Synchronizable node.
type Server struct {
	eng   *engine.Engine
	conn  *net.UDPConn
	addCh chan *player.Player
	seed  int64 // floor layout seed, shared with every client in the welcome

	mu      sync.Mutex
	clients map[string]*udpClient

	lastIDs map[uint64]bool // ids broadcast last tick, for despawn diffing
}

// RunServer starts the authoritative headless co-op server on addr (blocks).
func RunServer(addr string) error {
	uaddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}

	conn, err := net.ListenUDP("udp", uaddr)
	if err != nil {
		return err
	}

	log.Println("server listening on", conn.LocalAddr())

	core.Headless = true // build the world without ebiten sprites

	seed := time.Now().UnixNano()

	eng := engine.NewEngine(world.ViewW, world.ViewH)
	eng.Physics = &engine.PhysicsWorld{} // zero gravity: integrate velocity + wall push-out

	eng.Scenes.Goto(world.BuildServerFloor(seed))

	s := &Server{
		eng:     eng,
		conn:    conn,
		addCh:   make(chan *player.Player, 16),
		seed:    seed,
		clients: make(map[string]*udpClient),
		lastIDs: make(map[uint64]bool),
	}

	go s.readLoop()

	s.gameLoop() // blocks forever

	return nil
}

func spawnPos() engine.Vector2 {
	return engine.Vector2{X: world.RoomW / 2, Y: world.RoomH / 2}
}

// newServerPlayer builds an authoritative player fed by network input.
func newServerPlayer(pos engine.Vector2) (*player.Player, *netInput) {
	in := &netInput{}
	p := player.New() // authoritative; Headless skips the sprite
	p.Transform().Position = pos
	p.SetInput(in.read)

	return p, in
}

func (s *Server) gameLoop() {
	ticker := time.NewTicker(time.Second / tickRate)
	defer ticker.Stop()

	last := time.Now()
	for now := range ticker.C {
		dt := now.Sub(last).Seconds()
		last = now

		s.drainJoins()
		s.eng.Simulate(dt)
		s.announceDeaths()
		s.timeoutClients(now)
		s.broadcast()
	}
}

// announceDeaths posts a global log line the first time each player dies. Edge-
// detected via udpClient.dead so a corpse (which stays in the tree) is announced
// once, not every tick.
func (s *Server) announceDeaths() {
	var dead []string

	s.mu.Lock()

	for _, c := range s.clients {
		if c.player.IsDead() && !c.dead {
			c.dead = true
			dead = append(dead, c.player.Username())
		}
	}

	s.mu.Unlock()

	for _, name := range dead {
		s.logAll(fmt.Sprintf("%s died", name), core.LogGlobal)
	}
}

// logAll broadcasts a global game-log line to every connected client. A personal
// line is the same Msg with core.LogPersonal sent to one addr (WriteToUDP), so
// only that player sees it -- the recipient-scope seam.
func (s *Server) logAll(text string, kind core.LogKind) {
	s.sendToAll([]Msg{{T: msgLog, Text: text, LogKind: uint8(kind)}})
}

// drainJoins attaches newly joined players in the gameLoop so it can't race Simulate.
func (s *Server) drainJoins() {
	for {
		select {
		case p := <-s.addCh:
			s.eng.Scenes.Current().AddChild(p)
		default:
			return
		}
	}
}

func (s *Server) timeoutClients(now time.Time) {
	s.mu.Lock()

	gone := make([]*udpClient, 0, len(s.clients))

	for key, c := range s.clients {
		if now.UnixNano()-c.lastSeen.Load() <= int64(clientTimeout) {
			continue
		}

		gone = append(gone, c)

		delete(s.clients, key)
	}

	s.mu.Unlock()

	for _, c := range gone {
		c.player.QueueFree()
		log.Printf("player %d timed out", c.player.ID())
		s.sendToAll([]Msg{{T: msgDespawn, ID: uint64(c.player.ID())}})
		s.logAll(fmt.Sprintf("%s left", c.player.Username()), core.LogGlobal)
	}
}

// broadcast sends a snapshot for every server-owned Synchronizable node and a
// despawn for any id that was present last tick but is gone now (projectiles,
// expired swings, players who left), all batched into one frame.
func (s *Server) broadcast() {
	var snaps []Msg

	collectSnapshots(s.eng.Scenes.Root, &snaps)

	cur := make(map[uint64]bool, len(snaps))
	for _, m := range snaps {
		cur[m.ID] = true
	}

	for id := range s.lastIDs {
		if !cur[id] {
			snaps = append(snaps, Msg{T: msgDespawn, ID: id})
		}
	}

	s.lastIDs = cur

	if len(snaps) > 0 {
		s.sendToAll(snaps)
	}
}

// named is implemented by entities that carry a display name (players); the snap
// stamps it so the client can show it. Keeps collectSnapshots type-agnostic.
type named interface{ Username() string }

func collectSnapshots(n engine.Node, out *[]Msg) {
	if sync, ok := n.(engine.Synchronizable); ok && sync.Authority() == engine.AuthorityServer {
		snap := sync.NetworkSnapshot()
		m := Msg{
			T:     msgSnap,
			Kind:  snap.Kind,
			ID:    uint64(sync.ID()),
			X:     snap.Pos.X,
			Y:     snap.Pos.Y,
			State: uint8(snap.Extra["state"]),
			HP:    int(snap.Extra["hp"]),
			Ack:   uint64(snap.Extra["ack"]),
			FX:    snap.Extra["fx"],
			FY:    snap.Extra["fy"],
			Atk:   uint64(snap.Extra["atk"]),
		}

		if nm, ok := sync.(named); ok {
			m.Name = nm.Username()
		}

		*out = append(*out, m)
	}

	for _, c := range n.Children() {
		collectSnapshots(c, out)
	}
}

func (s *Server) sendToAll(frame []Msg) {
	data := encodeFrame(frame)

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.clients {
		_, _ = s.conn.WriteToUDP(data, c.addr)
	}
}

func (s *Server) readLoop() {
	buf := make([]byte, 2048)

	for {
		n, addr, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}

		msgs, err := decodeFrame(buf[:n])
		if err != nil {
			continue
		}

		s.handlePacket(addr, msgs)
	}
}

func (s *Server) handlePacket(addr *net.UDPAddr, msgs []Msg) {
	key := addr.String()

	s.mu.Lock()
	c := s.clients[key]
	s.mu.Unlock()

	for _, m := range msgs {
		switch m.T {
		case msgJoin:
			c = s.join(key, addr, c)
		case msgInput:
			if c != nil {
				c.input.set(m)
			}
		}
	}

	if c != nil {
		c.lastSeen.Store(time.Now().UnixNano())
	}
}

// join creates a player for a new addr and (re)sends the welcome. Resending is
// idempotent: a lost welcome is fixed by the client's next join retry.
func (s *Server) join(key string, addr *net.UDPAddr, c *udpClient) *udpClient {
	if c == nil {
		p, in := newServerPlayer(spawnPos())
		c = &udpClient{addr: addr, player: p, input: in}
		c.lastSeen.Store(time.Now().UnixNano())

		s.mu.Lock()
		s.clients[key] = c
		s.mu.Unlock()

		s.addCh <- p

		log.Printf("player %d (%s) joined (%s)", p.ID(), p.Username(), addr)
		s.logAll(fmt.Sprintf("%s joined", p.Username()), core.LogGlobal)
	}

	pos := spawnPos()
	welcome := encodeFrame([]Msg{{
		T: msgWelcome, YourID: uint64(c.player.ID()), X: pos.X, Y: pos.Y, Seed: s.seed,
	}})
	_, _ = s.conn.WriteToUDP(welcome, addr)

	return c
}
