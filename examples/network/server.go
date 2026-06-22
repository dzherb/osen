package main

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"osen/engine"
)

type serverPlayer struct {
	id  uint64
	pos engine.Vector2 // written by gameLoop, read by broadcast — both hold s.mu
	// input fields — written by client reader goroutine, read by gameLoop; all under s.mu
	dx, dy float64
	drag   bool
	tx, ty float64 // drag: absolute target position
}

type clientConn struct {
	id   uint64
	send chan Msg // buffered; drop on overflow so a slow client can't stall others
}

// Server is deliberately self-contained plain Go — no ebiten, no engine tree.
// The authoritative simulation is simple enough that pulling in the full engine
// would be premature.
type Server struct {
	nextID  atomic.Uint64
	mu      sync.Mutex // protects players + conns maps
	players map[uint64]*serverPlayer
	conns   map[uint64]*clientConn
}

func runServer(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	log.Println("server listening on", addr)

	s := &Server{
		players: make(map[uint64]*serverPlayer),
		conns:   make(map[uint64]*clientConn),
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

func (s *Server) gameLoop() {
	ticker := time.NewTicker(time.Second / tickRate)
	defer ticker.Stop()

	last := time.Now()
	for now := range ticker.C {
		dt := now.Sub(last).Seconds()
		last = now

		s.tick(dt)
		s.broadcast()
	}
}

const playerSpeed = 200.0 // pixels / second

func (s *Server) tick(dt float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, p := range s.players {
		if p.drag {
			// Drag: teleport to cursor — latency is visible on the client.
			p.pos.X = p.tx
			p.pos.Y = p.ty
		} else {
			p.pos.X += p.dx * playerSpeed * dt
			p.pos.Y += p.dy * playerSpeed * dt
		}
	}
}

func (s *Server) broadcast() {
	s.mu.Lock()

	snaps := make([]Msg, 0, len(s.players))
	for _, p := range s.players {
		snaps = append(snaps, Msg{T: "snap", ID: p.id, X: p.pos.X, Y: p.pos.Y})
	}

	conns := make([]*clientConn, 0, len(s.conns))
	for _, c := range s.conns {
		conns = append(conns, c)
	}

	s.mu.Unlock()

	for _, c := range conns {
		for _, snap := range snaps {
			select {
			case c.send <- snap:
			default: // slow client: drop rather than block the broadcast
			}
		}
	}
}

// registerPlayer snapshots existing players, adds the newcomer to the maps,
// and notifies all other clients of the new spawn. Returns the others list
// for the welcome message. Must be called before the write goroutine starts.
func (s *Server) registerPlayer(id uint64, cc *clientConn, sp *serverPlayer) []OtherInfo {
	s.mu.Lock()
	defer s.mu.Unlock()

	others := make([]OtherInfo, 0, len(s.players))
	for _, p := range s.players {
		others = append(others, OtherInfo{ID: p.id, X: p.pos.X, Y: p.pos.Y})
	}

	s.players[id] = sp
	s.conns[id] = cc

	for oid, oc := range s.conns {
		if oid != id {
			select {
			case oc.send <- Msg{T: "spawn", ID: id, X: sp.pos.X, Y: sp.pos.Y}:
			default:
			}
		}
	}

	return others
}

func (s *Server) handleConn(nc net.Conn) {
	id := s.nextID.Add(1)
	log.Printf("player %d connected (%s)", id, nc.RemoteAddr())

	cc := &clientConn{id: id, send: make(chan Msg, 128)}
	sp := &serverPlayer{id: id, pos: engine.Vector2{X: 320, Y: 240}}
	others := s.registerPlayer(id, cc, sp)

	// Welcome is sent directly (before the write goroutine starts) so it
	// arrives before any snap messages the gameLoop may have buffered.
	enc := json.NewEncoder(nc)
	_ = enc.Encode(Msg{T: "welcome", YourID: id, X: sp.pos.X, Y: sp.pos.Y, Others: others})

	go func() {
		for msg := range cc.send {
			if enc.Encode(msg) != nil {
				return
			}
		}
	}()

	sc := bufio.NewScanner(nc)
	for sc.Scan() {
		var msg Msg
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}

		if msg.T == msgTypeInput {
			s.mu.Lock()

			sp.dx, sp.dy = msg.DX, msg.DY
			sp.drag = msg.Drag
			sp.tx, sp.ty = msg.TX, msg.TY

			s.mu.Unlock()
		}
	}

	// Cleanup: remove player, notify remaining clients.
	s.mu.Lock()
	delete(s.players, id)
	delete(s.conns, id)

	for _, oc := range s.conns {
		select {
		case oc.send <- Msg{T: "despawn", ID: id}:
		default:
		}
	}

	s.mu.Unlock()
	close(cc.send)

	_ = nc.Close()

	log.Printf("player %d disconnected", id)
}
