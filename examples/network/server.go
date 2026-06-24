package main

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"sync"
	"time"

	"osen/engine"
)

type clientConn struct {
	id   engine.NodeID
	send chan Msg // buffered; drop on overflow so a slow client can't stall others
}

// Server runs the engine headless: the same node types as the client, driven
// by Engine.Simulate on a fixed ticker with no window. It owns no per-object
// logic — crates and players simulate themselves in their own Update — so it
// only routes input, runs the tick, and broadcasts whatever Synchronizable
// nodes report. Adding a new object type touches none of this.
//
// Concurrency model: the scene graph is touched only by the gameLoop
// goroutine. Connection goroutines hand off joins/leaves through channels and
// write input straight onto their own ServerPlayer (guarded by the player's
// own mutex). The conns map is the one piece shared with broadcast, under mu.
type Server struct {
	eng     *engine.Engine
	addCh   chan *ServerPlayer
	leaveCh chan engine.NodeID

	mu      sync.Mutex
	conns   map[engine.NodeID]*clientConn
	players map[engine.NodeID]*ServerPlayer // gameLoop-only; for QueueFree on leave
}

func runServer(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	log.Println("server listening on", addr)

	eng := engine.NewEngine(screenW, screenH)
	eng.Scenes.Goto(newServerScene())

	s := &Server{
		eng:     eng,
		addCh:   make(chan *ServerPlayer, 16),
		leaveCh: make(chan engine.NodeID, 16),
		conns:   make(map[engine.NodeID]*clientConn),
		players: make(map[engine.NodeID]*ServerPlayer),
	}

	go s.gameLoop()

	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}

		go s.handleConn(c)
	}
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

		s.applyJoinsLeaves()
		s.eng.Simulate(dt)
		s.broadcast()
	}
}

// applyJoinsLeaves is the only place the scene graph is mutated, keeping it off
// the connection goroutines and out of a data race with Simulate.
func (s *Server) applyJoinsLeaves() {
	for {
		select {
		case p := <-s.addCh:
			s.eng.Scenes.Current().AddChild(p)
			s.players[p.ID()] = p
		case id := <-s.leaveCh:
			if p, ok := s.players[id]; ok {
				p.QueueFree()
				delete(s.players, id)
			}

			s.sendToAll(Msg{T: msgTypeDespawn, ID: uint64(id)})
		default:
			return
		}
	}
}

// broadcast walks the live tree and sends a snapshot for every server-owned
// Synchronizable node. It neither knows nor cares which concrete types exist.
func (s *Server) broadcast() {
	var snaps []Msg

	collectSnapshots(s.eng.Scenes.Root, &snaps)

	for _, m := range snaps {
		s.sendToAll(m)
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

func (s *Server) sendToAll(m Msg) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.conns {
		select {
		case c.send <- m:
		default: // slow client: drop rather than block the broadcast
		}
	}
}

func (s *Server) handleConn(nc net.Conn) {
	player := newServerPlayer(engine.Vector2{X: 320, Y: 240})
	id := player.ID()
	log.Printf("player %d connected (%s)", id, nc.RemoteAddr())

	cc := &clientConn{id: id, send: make(chan Msg, 128)}

	s.mu.Lock()
	s.conns[id] = cc
	s.mu.Unlock()

	s.addCh <- player

	// Welcome is written directly so it reliably arrives before any snapshot,
	// telling the client which node id is its own.
	enc := json.NewEncoder(nc)
	_ = enc.Encode(Msg{T: msgTypeWelcome, YourID: uint64(id), X: 320, Y: 240})

	go func() {
		for m := range cc.send {
			if enc.Encode(m) != nil {
				return
			}
		}
	}()

	sc := bufio.NewScanner(nc)
	for sc.Scan() {
		var m Msg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}

		if m.T == msgTypeInput {
			player.setInput(m)
		}
	}

	// Disconnect: drop the conn (under mu, so broadcast can't be mid-send to
	// it), close its queue to end the writer goroutine, then let the gameLoop
	// free the node and notify the others.
	s.mu.Lock()
	delete(s.conns, id)
	s.mu.Unlock()

	close(cc.send)

	s.leaveCh <- id

	_ = nc.Close()

	log.Printf("player %d disconnected", id)
}
