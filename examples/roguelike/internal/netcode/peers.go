package netcode

import (
	"log"
	"net"
	"sync"
	"time"

	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// peers is the co-op server's client roster and UDP transport: it owns the
// socket and the connected-client set, and is the single place that reaches
// them. Everything that needs to talk to clients -- the Server's orchestration,
// serverLog, serverHost.Players -- depends on peers, not on each other or on a
// grab-bag of Server methods. So the transport has one home instead of leaking
// out of Server, and no collaborator has to hold the whole Server to send a
// datagram.
type peers struct {
	conn *net.UDPConn

	mu       sync.Mutex
	clients  map[string]*udpClient
	hostHero core.PlayerIdentity // first hero to join: whose world this is (LAN discovery)
}

func newPeers(conn *net.UDPConn) *peers {
	return &peers{conn: conn, clients: make(map[string]*udpClient)}
}

// get returns the client registered for addr key, or nil.
func (p *peers) get(key string) *udpClient {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.clients[key]
}

// add registers c under key and, if it is the first ever, records its hero as
// the host (whose world this is, advertised in LAN discovery).
func (p *peers) add(key string, c *udpClient, pid core.PlayerIdentity) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hostHero == "" {
		p.hostHero = pid // first to join dials in before discovery can find it
	}

	p.clients[key] = c
}

// host returns the host hero id (empty until the first client joins).
func (p *peers) host() core.PlayerIdentity {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.hostHero
}

// timedOut removes and returns every client silent for longer than d as of now.
func (p *peers) timedOut(now time.Time, d time.Duration) []*udpClient {
	p.mu.Lock()
	defer p.mu.Unlock()

	var gone []*udpClient

	for key, c := range p.clients {
		if now.UnixNano()-c.lastSeen.Load() > int64(d) {
			gone = append(gone, c)

			delete(p.clients, key)
		}
	}

	return gone
}

// removeByName removes and returns every connected client -- except the one at
// exceptKey -- whose player's username case-insensitively matches name. Names
// aren't unique, so several may match; exceptKey keeps the host from kicking
// itself on a name collision. Used by /kick.
func (p *peers) removeByName(name, exceptKey string) []*udpClient {
	p.mu.Lock()
	defer p.mu.Unlock()

	var gone []*udpClient

	for key, c := range p.clients {
		if key == exceptKey {
			continue
		}

		if core.SameName(c.player.Username(), name) {
			gone = append(gone, c)

			delete(p.clients, key)
		}
	}

	return gone
}

// spawnedPlayers returns the players already in the world; a client still
// creating its hero (not yet parented into the tree) is left out.
func (p *peers) spawnedPlayers() []*player.Player {
	p.mu.Lock()
	defer p.mu.Unlock()

	ps := make([]*player.Player, 0, len(p.clients))

	for _, c := range p.clients {
		if c.player.Parent() != nil {
			ps = append(ps, c.player)
		}
	}

	return ps
}

// addrOf resolves a player to its socket (linear scan; the party is small).
func (p *peers) addrOf(pl *player.Player) (*net.UDPAddr, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, c := range p.clients {
		if c.player == pl {
			return c.addr, true
		}
	}

	return nil, false
}

// sendAll delivers frame to every connected client.
func (p *peers) sendAll(frame []Msg) {
	datagrams := encodeFrames(frame)

	p.mu.Lock()
	defer p.mu.Unlock()

	for _, c := range p.clients {
		p.write(c.addr, datagrams)
	}
}

// sendTo delivers frame to the client at addr.
func (p *peers) sendTo(addr *net.UDPAddr, frame []Msg) {
	p.write(addr, encodeFrames(frame))
}

// sendExcept delivers frame to every client but the one at addr.
func (p *peers) sendExcept(addr *net.UDPAddr, frame []Msg) {
	datagrams := encodeFrames(frame)

	p.mu.Lock()
	defer p.mu.Unlock()

	for _, c := range p.clients {
		if c.addr.String() == addr.String() {
			continue
		}

		p.write(c.addr, datagrams)
	}
}

// writeTimeout bounds a single UDP write so a full kernel send buffer (a big
// burst, a wedged socket) can't stall the gameLoop that calls this on the hot
// path. UDP writes don't wait on the client, so this only ever trips on our own
// buffer filling; the tick is ~33ms, so a few ms of slack is plenty.
const writeTimeout = 5 * time.Millisecond

// write sends each datagram to addr, logging a failed write (a full send buffer,
// an oversize payload, or the deadline) instead of dropping it silently -- the
// swallowed error used to hide the snapshot floods that froze entities.
func (p *peers) write(addr *net.UDPAddr, datagrams [][]byte) {
	for _, data := range datagrams {
		_ = p.conn.SetWriteDeadline(time.Now().Add(writeTimeout))

		if _, err := p.conn.WriteToUDP(data, addr); err != nil {
			log.Printf("net: write to %s failed: %v", addr, err)
		}
	}
}
