package main

import (
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"osen/engine"
)

// clientTimeout drops a peer whose datagrams stop arriving. Inputs double as
// keepalives (the client sends one every frame), so this only fires on a real
// disconnect/crash, not on an idle-but-connected player.
const clientTimeout = 5 * time.Second

// spawnX/spawnY is where a new player (and its welcome) starts.
const (
	spawnX = 320
	spawnY = 240
)

// udpClient is one peer, keyed by its UDP address. UDP is connectionless, so
// "connected" just means "we've heard a join from this addr and haven't timed
// it out".
type udpClient struct {
	addr     *net.UDPAddr
	player   *ServerPlayer
	lastSeen atomic.Int64 // unix nanos; written by the read loop, read by the gameLoop
}

// Server runs the engine headless over a single UDP socket. There is no
// per-connection goroutine: one read loop demultiplexes datagrams by source
// address, the gameLoop ticks the sim and broadcasts. It owns no per-object
// logic — crates and players simulate themselves — so it only routes input,
// ticks, and broadcasts whatever Synchronizable nodes report.
//
// Concurrency: the scene graph is mutated only by the gameLoop (joins arrive via
// addCh). The clients map is shared between the read loop (join, lastSeen) and
// the gameLoop (broadcast, timeout) under mu. A *net.UDPConn is safe for
// concurrent writes, so welcome (read loop) and snapshots (gameLoop) can race.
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

	eng := engine.NewEngine(screenW, screenH)
	eng.Scenes.Goto(newServerScene())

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

// newServerScene builds the authoritative world. Spawning the shared crates is
// the scene's job, not the server loop's.
func newServerScene() engine.Node {
	scene := engine.NewScene()

	positions := []engine.Vector2{
		{X: 200, Y: 160}, {X: 440, Y: 160},
		{X: 200, Y: 320}, {X: 440, Y: 320},
	}
	for _, p := range positions {
		scene.AddChild(newServerCrate(p))
	}

	return scene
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

// drainJoins attaches newly joined players to the scene -- the only scene
// mutation, kept in the gameLoop so it can't race Simulate.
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

// timeoutClients drops peers gone silent past clientTimeout, freeing the node
// and telling everyone else it left.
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
		s.sendToAll([]Msg{{T: msgTypeDespawn, ID: uint64(c.player.ID())}})
	}
}

// broadcast walks the live tree and sends a snapshot for every server-owned
// Synchronizable node. The whole tick's snapshots go out as one frame (one
// datagram), not one message each. It neither knows nor cares which concrete
// types exist.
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
		m := Msg{
			T:    msgTypeSnap,
			ID:   uint64(sync.ID()),
			Kind: snap.Kind,
			X:    snap.Pos.X,
			Y:    snap.Pos.Y,
		}
		// Per-type fields ride Extra: players set "ack"/"ping", crates set
		// "vx"/"vy". Absent keys read as 0, so the loop stays generic -- no switch.
		m.Ack = uint64(snap.Extra["ack"])
		m.VX, m.VY = snap.Extra["vx"], snap.Extra["vy"]
		m.Ping = snap.Extra["ping"]
		*out = append(*out, m)
	}

	for _, c := range n.Children() {
		collectSnapshots(c, out)
	}
}

// sendToAll encodes one frame and fires it (best-effort, like real UDP) to every
// client's address.
func (s *Server) sendToAll(frame []Msg) {
	data := encodeFrame(frame)

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.clients {
		_, _ = s.conn.WriteToUDP(data, c.addr)
	}
}

// readLoop demultiplexes datagrams by source address. A malformed datagram is
// dropped, never fatal.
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
		case msgTypeJoin:
			c = s.join(key, addr, c)
		case msgTypeInput:
			if c != nil {
				c.player.setInput(m)
			}
		}
	}

	if c != nil { // any packet refreshes the keepalive
		c.lastSeen.Store(time.Now().UnixNano())
	}
}

// join creates a player for a new addr (handed to the gameLoop via addCh) and
// (re)sends the welcome. Resending is idempotent: a lost welcome is fixed by the
// client's next join retry, which is how the client learns its own node id over
// an unreliable link.
func (s *Server) join(key string, addr *net.UDPAddr, c *udpClient) *udpClient {
	if c == nil {
		player := newServerPlayer(engine.Vector2{X: spawnX, Y: spawnY})
		c = &udpClient{addr: addr, player: player}
		c.lastSeen.Store(time.Now().UnixNano())

		s.mu.Lock()
		s.clients[key] = c
		s.mu.Unlock()

		s.addCh <- player

		log.Printf("player %d joined (%s)", player.ID(), addr)
	}

	welcome := encodeFrame([]Msg{{
		T: msgTypeWelcome, YourID: uint64(c.player.ID()), X: spawnX, Y: spawnY,
	}})
	_, _ = s.conn.WriteToUDP(welcome, addr)

	return c
}
