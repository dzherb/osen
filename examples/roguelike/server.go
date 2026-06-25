package main

import (
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"osen/engine"
	"osen/examples/roguelike/game"
)

// clientTimeout drops a peer whose datagrams stop arriving. Inputs double as
// keepalives, so this only fires on a real disconnect.
const clientTimeout = 5 * time.Second

// udpClient is one peer, keyed by its UDP address.
type udpClient struct {
	addr     *net.UDPAddr
	player   *ServerPlayer
	lastSeen atomic.Int64 // unix nanos; read-loop writes, gameLoop reads
}

// Server runs the floor headless over one UDP socket: a read loop demultiplexes
// datagrams by source address, the gameLoop ticks Simulate and broadcasts. It
// owns no per-object logic -- players simulate themselves -- so it only routes
// input, ticks, and broadcasts whatever Synchronizable nodes report.
type Server struct {
	eng   *engine.Engine
	conn  *net.UDPConn
	addCh chan *ServerPlayer

	mu      sync.Mutex
	clients map[string]*udpClient
}

func runServer(addr string) error {
	uaddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}

	conn, err := net.ListenUDP("udp", uaddr)
	if err != nil {
		return err
	}

	log.Println("server listening on", conn.LocalAddr())

	game.Headless = true // build the world without ebiten sprites

	eng := engine.NewEngine(game.ViewW, game.ViewH)
	eng.Physics = &engine.PhysicsWorld{} // zero gravity: integrate velocity + wall push-out

	scene := engine.NewScene()
	scene.AddChild(game.NewStartRoom())
	eng.Scenes.Goto(scene)

	s := &Server{
		eng:     eng,
		conn:    conn,
		addCh:   make(chan *ServerPlayer, 16),
		clients: make(map[string]*udpClient),
	}

	go s.readLoop()

	s.gameLoop() // blocks forever

	return nil
}

func spawnPos() engine.Vector2 {
	return engine.Vector2{X: game.RoomW / 2, Y: game.RoomH / 2}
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
		s.timeoutClients(now)
		s.broadcast()
	}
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
	}
}

// broadcast sends a snapshot for every server-owned Synchronizable node, batched
// into one frame.
func (s *Server) broadcast() {
	var snaps []Msg

	collectSnapshots(s.eng.Scenes.Root, &snaps)

	if len(snaps) > 0 {
		s.sendToAll(snaps)
	}
}

func collectSnapshots(n engine.Node, out *[]Msg) {
	if sync, ok := n.(engine.Synchronizable); ok && sync.Authority() == engine.AuthorityServer {
		snap := sync.NetworkSnapshot()
		*out = append(*out, Msg{
			T:   msgSnap,
			ID:  uint64(sync.ID()),
			X:   snap.Pos.X,
			Y:   snap.Pos.Y,
			Ack: uint64(snap.Extra["ack"]),
		})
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
				c.player.setInput(m)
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
		player := newServerPlayer(spawnPos())
		c = &udpClient{addr: addr, player: player}
		c.lastSeen.Store(time.Now().UnixNano())

		s.mu.Lock()
		s.clients[key] = c
		s.mu.Unlock()

		s.addCh <- player

		log.Printf("player %d joined (%s)", player.ID(), addr)
	}

	pos := spawnPos()
	welcome := encodeFrame([]Msg{{
		T: msgWelcome, YourID: uint64(c.player.ID()), X: pos.X, Y: pos.Y,
	}})
	_, _ = s.conn.WriteToUDP(welcome, addr)

	return c
}
