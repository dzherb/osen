package netcode

import (
	"fmt"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LAN discovery lets the join screen list servers on the local network with no
// typed address. A server answers multicast probes with its game port, world
// name and host hero; a client multicasts a probe each second and collects the
// replies. Multicast (not broadcast) so several clients/servers can share one
// host without fighting over a socket, and it stays link-local (TTL 1) by
// default -- a LAN convenience, no auth, no cross-subnet.
// ponytail: fixed group/port, positional text payload (not the game codec).
var discoveryGroup = &net.UDPAddr{ //nolint:gochecknoglobals
	IP:   net.IPv4(239, 255, 42, 99),
	Port: 7778,
}

const (
	discoveryProbe = "osen-rl?" // client -> group
	discoveryReply = "osen-rl!" // server -> client, then "port\nworld\nhero"

	discoveryInterval = time.Second     // how often a client re-probes
	discoveryTTL      = 3 * time.Second // drop a server quiet for this long
)

// serveDiscovery answers LAN discovery probes so clients can find this server
// without a typed address. gamePort is the port clients should dial (separate
// from the discovery port). Best-effort: if the group can't be joined (no
// multicast route), discovery is simply off and players type the address.
func (s *Server) serveDiscovery(gamePort int) {
	conn, err := net.ListenMulticastUDP("udp4", nil, discoveryGroup)
	if err != nil {
		log.Println("LAN discovery disabled:", err)

		return
	}

	defer func() { _ = conn.Close() }()

	buf := make([]byte, 64)

	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}

		if string(buf[:n]) != discoveryProbe {
			continue
		}

		_, _ = conn.WriteToUDP(s.discoveryInfo(gamePort), from)
	}
}

// discoveryInfo is the reply payload: the game port, the world name, and the
// host hero's name (empty until they pick one). Single-line fields joined by
// newlines -- world and hero names are typed in one-line inputs, so they carry
// none.
func (s *Server) discoveryInfo(gamePort int) []byte {
	s.mu.Lock()
	host := s.hostHero
	s.mu.Unlock()

	hero := ""

	if host != "" {
		if h, _ := s.world.HeroFor(host); h != nil {
			hero = h.Name
		}
	}

	return []byte(fmt.Sprintf("%s%d\n%s\n%s", discoveryReply, gamePort, s.world.Name, hero))
}

// LANServer is a server discovered on the local network.
type LANServer struct {
	Addr  string // host:port to dial
	World string
	Hero  string // host's hero name; empty if not chosen yet
}

// Discovery scans the LAN for servers in the background. The join screen calls
// Servers() each frame and Close() when it leaves the page.
type Discovery struct {
	conn *net.UDPConn
	done chan struct{}
	once sync.Once

	mu   sync.Mutex
	seen map[string]lanEntry // key: server addr
}

type lanEntry struct {
	srv  LANServer
	last time.Time
}

// NewDiscovery starts scanning: an ephemeral socket multicasts probes and reads
// the unicast replies. Close stops it.
func NewDiscovery() (*Discovery, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}

	d := &Discovery{conn: conn, done: make(chan struct{}), seen: map[string]lanEntry{}}

	go d.probeLoop()
	go d.readLoop()

	return d, nil
}

func (d *Discovery) Close() {
	d.once.Do(func() {
		close(d.done)
		_ = d.conn.Close() // unblocks readLoop's Read
	})
}

// Servers returns the currently-known servers, dropping any gone quiet past the
// TTL, sorted by address for a stable menu order.
func (d *Discovery) Servers() []LANServer {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	out := make([]LANServer, 0, len(d.seen))

	for k, e := range d.seen {
		if now.Sub(e.last) > discoveryTTL {
			delete(d.seen, k)

			continue
		}

		out = append(out, e.srv)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Addr < out[j].Addr })

	return out
}

func (d *Discovery) probeLoop() {
	t := time.NewTicker(discoveryInterval)
	defer t.Stop()

	probe := []byte(discoveryProbe)
	_, _ = d.conn.WriteToUDP(probe, discoveryGroup) // probe once right away

	for {
		select {
		case <-d.done:
			return
		case <-t.C:
			_, _ = d.conn.WriteToUDP(probe, discoveryGroup)
		}
	}
}

func (d *Discovery) readLoop() {
	buf := make([]byte, 256)

	for {
		n, from, err := d.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}

		srv, ok := parseReply(buf[:n], from.IP)
		if !ok {
			continue
		}

		d.mu.Lock()
		d.seen[srv.Addr] = lanEntry{srv: srv, last: time.Now()}
		d.mu.Unlock()
	}
}

// parseReply turns a server's reply into a LANServer, dialing the sender IP at
// the port the server advertised. False for anything not a well-formed reply.
func parseReply(b []byte, ip net.IP) (LANServer, bool) {
	body, ok := strings.CutPrefix(string(b), discoveryReply)
	if !ok {
		return LANServer{}, false
	}

	parts := strings.SplitN(body, "\n", 3)
	if len(parts) != 3 {
		return LANServer{}, false
	}

	if _, err := strconv.Atoi(parts[0]); err != nil {
		return LANServer{}, false
	}

	return LANServer{
		Addr:  net.JoinHostPort(ip.String(), parts[0]),
		World: parts[1],
		Hero:  parts[2],
	}, true
}
