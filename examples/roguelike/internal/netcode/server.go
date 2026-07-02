package netcode

import (
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/i18n"
	"osen/examples/roguelike/internal/level"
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
	newHero  bool         // hero was created on this join -> welcome asks for a name
}

// Server runs the floor headless over one UDP socket: a read loop demultiplexes
// datagrams by source address, the gameLoop ticks Simulate and broadcasts. The
// game itself (players, enemies, rooms, projectiles) is the real gameplay
// package -- the server is authoritative and owns no per-object logic, it only
// routes input, ticks, and broadcasts every server-owned Synchronizable node.
type Server struct {
	eng   *engine.Engine
	conn  *net.UDPConn
	addCh chan *udpClient
	world *world.World // the save: holds the heroes joined clients map to

	// The reality director (shared with single-player) drives city<->forest from
	// the Persistent bucket. realityResend is gameLoop-owned; reality + seed mirror
	// the director's current place under mu because the read loop reads them for
	// the welcome (the director updates the mirror via serverHost.OnSwitch).
	director      *level.RealityDirector
	realityResend int          // ticks left to re-broadcast the active reality (UDP reliability)
	reality       core.Reality // mu
	seed          int64        // mu: current forest seed, shared in welcome/reality

	commands *level.CommandSet // slash-commands; gated by world.CommandsEnabled
	cmdCh    chan pendingCmd   // commands queued by the read loop, run on the gameLoop

	mu       sync.Mutex
	clients  map[string]*udpClient
	hostHero core.PlayerID // first hero to join: whose world this is, shown in LAN discovery

	lastIDs   map[uint64]bool // persistent ids broadcast last tick, for despawn diffing
	announced map[uint64]bool // one-shot ids already sent, so each births exactly once
}

// pendingCmd is a command line awaiting execution on the gameLoop goroutine
// (commands mutate the scene, so they can't run on the read loop). addr is the
// sender, for the private reply.
type pendingCmd struct {
	text string
	addr *net.UDPAddr
}

// realityResends spreads a reality switch over a few ticks so a dropped datagram
// doesn't leave a client stuck in the old place (clients ignore redundant ones).
const realityResends = 6

// RunServer starts the authoritative headless co-op server on addr (blocks),
// hosting the named world.
func RunServer(addr, worldName string) error {
	uaddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}

	// Bind all interfaces on the port, not just the resolved host: a "localhost"
	// addr would bind loopback only, but LAN discovery advertises our routable IP,
	// so a teammate dialing that IP must reach us. ponytail: bind a specific
	// interface here if a host ever needs to.
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: uaddr.Port})
	if err != nil {
		return err
	}

	log.Println("server listening on", conn.LocalAddr())

	core.Headless = true // build the world without ebiten sprites

	eng := engine.NewEngine(level.ViewW, level.ViewH)
	eng.Physics = &engine.PhysicsWorld{}  // zero gravity: integrate velocity + wall push-out
	eng.Scenes.Persistent.SetZIndex(1000) // so the director updates after the scene

	s := &Server{
		eng:       eng,
		conn:      conn,
		addCh:     make(chan *udpClient, 16),
		world:     world.NewWorld(worldName),
		reality:   core.City,
		seed:      time.Now().UnixNano(),
		commands:  level.DefaultCommands(),
		cmdCh:     make(chan pendingCmd, 16),
		clients:   make(map[string]*udpClient),
		lastIDs:   make(map[uint64]bool),
		announced: make(map[uint64]bool),
	}

	// Everyone starts in the city hub; the forest is generated when the party
	// gathers at the gate. The same director runs single-player -- only the host
	// (a serverHost: broadcasts switches, builds headless scenes) differs.
	s.director = level.NewRealityDirector(eng, &serverHost{s: s})
	eng.Scenes.Persistent.AddChild(s.director)
	s.director.EnterCity()

	go s.readLoop()
	go s.serveDiscovery(conn.LocalAddr().(*net.UDPAddr).Port) // answer LAN discovery probes

	s.gameLoop() // blocks forever

	return nil
}

func spawnPos() engine.Vector2 {
	return engine.Vector2{X: level.RoomW / 2, Y: level.RoomH / 2}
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

	// Fixed timestep: the client predicts at a regular cadence (one command per
	// frame, dt = 1/TPS), so the server must integrate each tick by the matching
	// fixed step. Using the real (jittery) elapsed time here makes the server's
	// distance per tick wander from what the client predicted, and every snapshot
	// then rubber-bands the local player. A long pause makes the sim briefly run in
	// slow motion instead of teleporting -- the right trade for a predicted client.
	const dt = 1.0 / tickRate

	for now := range ticker.C {
		s.drainJoins()
		s.drainCommands()  // run queued slash-commands here, where scene mutation is safe
		s.eng.Simulate(dt) // ticks the director (Persistent): may switch reality + broadcast
		s.announceDeaths()
		s.resendReality()
		s.timeoutClients(now)
		s.broadcast()
	}
}

// resendReality re-broadcasts the active reality for a few ticks after a switch,
// so a dropped switch datagram can't strand a client (clients ignore the ones
// that match where they already are).
func (s *Server) resendReality() {
	if s.realityResend <= 0 {
		return
	}

	s.realityResend--

	s.mu.Lock()
	r, seed := s.reality, s.seed
	s.mu.Unlock()

	s.sendToAll([]Msg{{T: msgReality, Reality: uint8(r), Seed: seed}})
}

// serverHost adapts the co-op server to level.RealityHost: the shared reality
// director carries the spawned players, builds headless scenes, logs to every
// client, and broadcasts each switch (mirroring reality+seed for the welcome).
type serverHost struct{ s *Server }

func (h *serverHost) Players() []*player.Player {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()

	ps := make([]*player.Player, 0, len(h.s.clients))

	for _, c := range h.s.clients {
		if c.player.Parent() != nil { // spawned; a player still creating is left out
			ps = append(ps, c.player)
		}
	}

	return ps
}

func (h *serverHost) BuildScene(
	r core.Reality, seed int64, players []*player.Player,
) (*engine.Scene, *level.ForestGate) {
	return level.BuildAuthoritativeReality(r, seed, players)
}

func (h *serverHost) Log(text string) { h.s.logAll(text) }

func (h *serverHost) OnSwitch(r core.Reality, seed int64) {
	h.s.mu.Lock()
	h.s.reality, h.s.seed = r, seed
	h.s.mu.Unlock()

	h.s.realityResend = realityResends
	h.s.sendToAll([]Msg{{T: msgReality, Reality: uint8(r), Seed: seed}})
}

// announceDeaths posts a global log line the first time each player dies. Edge-
// detected via udpClient.dead so a corpse (which stays in the tree) is announced
// once, not every tick.
func (s *Server) announceDeaths() {
	var dead []*udpClient

	s.mu.Lock()

	for _, c := range s.clients {
		if !c.player.IsDead() {
			c.dead = false // alive again (revived): re-arm so a later death announces

			continue
		}

		if !c.dead {
			c.dead = true
			dead = append(dead, c)
		}
	}

	s.mu.Unlock()

	// Same rule as single-player (core.AnnounceDeath): the victim gets the personal
	// "You died", everyone else the global line. Here the sinks are network sends,
	// and the victim is simply not sent the global -- nothing for the client to
	// skip. This is the one place that knows each player's addr.
	for _, c := range dead {
		core.AnnounceDeath(c.player.Username(),
			func(text string) { s.logTo(c.addr, text, core.LogPersonal) },
			func(text string) { s.logExcept(c.addr, text, core.LogGlobal) })
	}
}

// logAll broadcasts a global game-log line to every connected client.
func (s *Server) logAll(text string) {
	s.sendToAll(logFrame(text, core.LogGlobal))
}

// chatExcept broadcasts a chat line to every client but the sender, who already
// echoed it locally on send (so there's no send->server->back round-trip gap).
// The name travels with the body; each client colours it from the name itself.
func (s *Server) chatExcept(sender *net.UDPAddr, name, body string) {
	data := encodeFrame([]Msg{{T: msgLog, Text: body, LogKind: uint8(core.LogGlobal), Name: name}})

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.clients {
		if c.addr.String() == sender.String() {
			continue
		}

		_, _ = s.conn.WriteToUDP(data, c.addr)
	}
}

// logTo sends a game-log line to one client (e.g. a personal "You died").
func (s *Server) logTo(addr *net.UDPAddr, text string, kind core.LogKind) {
	_, _ = s.conn.WriteToUDP(encodeFrame(logFrame(text, kind)), addr)
}

// logExcept broadcasts a game-log line to every client but one -- the seam that
// gives the addressed player a personal line in place of the global one.
func (s *Server) logExcept(addr *net.UDPAddr, text string, kind core.LogKind) {
	data := encodeFrame(logFrame(text, kind))

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.clients {
		if c.addr.String() == addr.String() {
			continue
		}

		_, _ = s.conn.WriteToUDP(data, c.addr)
	}
}

func logFrame(text string, kind core.LogKind) []Msg {
	return []Msg{{T: msgLog, Text: text, LogKind: uint8(kind)}}
}

// drainJoins attaches newly joined players in the gameLoop so it can't race
// Simulate. Joining mid-run (the forest) drops you in as a spectator ghost until
// the next city return revives the party. Marking the client already-dead keeps
// announceDeaths from reporting the ghost as a death (the join is logged instead).
// Reality is read here on the gameLoop goroutine, the only one that writes it.
func (s *Server) drainJoins() {
	for {
		select {
		case c := <-s.addCh:
			s.eng.Scenes.Current().AddChild(c.player)

			if s.reality == core.Forest {
				c.player.EnterGhost()
				c.dead = true
			}
		default:
			return
		}
	}
}

// drainCommands runs the slash-commands the read loop queued, on the gameLoop
// goroutine where scene mutation (a /rerun rebuild) is safe. The reply is a
// private log line to the sender; the world flag gates the whole system.
func (s *Server) drainCommands() {
	for {
		select {
		case pc := <-s.cmdCh:
			s.commands.Dispatch(pc.text, s.world.CommandsEnabled, level.CommandContext{
				Director: s.director,
				Reply:    func(line string) { s.logTo(pc.addr, line, core.LogPersonal) },
			})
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
		s.sendToAll([]Msg{{T: msgDespawn, ID: uint64(c.player.NetworkID())}})

		// Only announce a leave for a player who was announced joining -- a hero
		// that disconnected mid-naming was never named, so it leaves silently.
		if name := c.player.Username(); name != "" {
			s.logAll(i18n.Tf("hero.left", name))
		}
	}
}

// broadcast sends a snapshot for every server-owned Synchronizable node and a
// despawn for any persistent id that was present last tick but is gone now
// (projectiles, expired swings, players who left). OneShot nodes (blood and
// other fire-and-forget visuals) are announced exactly once at birth and never
// despawned -- each client runs out their short life on its own. All batched
// into one frame.
func (s *Server) broadcast() {
	sc := snapCollector{
		cur:       map[uint64]bool{},
		seen:      map[uint64]bool{},
		announced: s.announced,
	}
	sc.walk(s.eng.Scenes.Root)

	s.announced = sc.seen // forget one-shots that have since expired

	snaps := sc.out
	for id := range s.lastIDs {
		if !sc.cur[id] {
			snaps = append(snaps, Msg{T: msgDespawn, ID: id})
		}
	}

	s.lastIDs = sc.cur

	if len(snaps) > 0 {
		s.sendToAll(snaps)
	}
}

// snapCollector walks the tree once, turning every server-authority
// Synchronizable into a generic snap message. It's wholly type-agnostic: a node
// reports its own Kind + Extra/Strings, so adding an entity touches the registry
// and the entity, never this code.
type snapCollector struct {
	out       []Msg
	cur       map[uint64]bool // persistent ids this tick (drives despawn diffing)
	seen      map[uint64]bool // one-shot ids present this tick (becomes next announced)
	announced map[uint64]bool // one-shot ids already sent (read-only this pass)
}

func (sc *snapCollector) walk(n engine.Node) {
	if sync, ok := n.(engine.Synchronizable); ok && sync.Authority() == engine.AuthorityServer {
		id := uint64(sync.NetworkID())
		if _, oneShot := n.(core.OneShot); oneShot {
			sc.seen[id] = true
			if !sc.announced[id] {
				sc.out = append(sc.out, snapMsg(sync))
			}
		} else {
			sc.cur[id] = true
			sc.out = append(sc.out, snapMsg(sync))
		}
	}

	for _, c := range n.Children() {
		sc.walk(c)
	}
}

// snapMsg serializes a node's snapshot into the generic wire message, including
// the network id of its parent so the client can rebuild the real tree (and a
// child like blood follows its host). ParentID is 0 when the parent isn't a
// networked node -- the client attaches those at the scene root.
func snapMsg(sync engine.Synchronizable) Msg {
	snap := sync.NetworkSnapshot()

	var parentID uint64
	if p, ok := sync.Parent().(engine.Synchronizable); ok &&
		p.Authority() == engine.AuthorityServer {
		parentID = uint64(p.NetworkID())
	}

	return Msg{
		T:        msgSnap,
		Kind:     snap.Kind,
		ID:       uint64(sync.NetworkID()),
		ParentID: parentID,
		X:        snap.Pos.X,
		Y:        snap.Pos.Y,
		Rot:      snap.Rot,
		Extra:    snap.Extra,
		Strings:  snap.Strings,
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
		if m.T == msgJoin { // the only message that creates/reassigns the client
			c = s.join(key, addr, c, core.PlayerID(m.PlayerID))

			continue
		}

		if c != nil {
			s.handleClientMsg(c, addr, m)
		}
	}

	if c != nil {
		c.lastSeen.Store(time.Now().UnixNano())
	}
}

// handleClientMsg dispatches a message from an already-joined client (everything
// but the join itself, which creates the client).
func (s *Server) handleClientMsg(c *udpClient, addr *net.UDPAddr, m Msg) {
	switch m.T {
	case msgInput:
		c.input.set(m)
	case msgSetName:
		s.setName(c, m.Name)
	case msgChat:
		// The client sends only the text; the server attaches the sender's name
		// (so it can't spoof another player) and re-clamps the length as a trust
		// boundary, then broadcasts to everyone but the sender (who echoed it).
		if name := c.player.Username(); name != "" {
			s.chatExcept(addr, name, core.ClampChatText(m.Text))
		}
	case msgCmd:
		// Queue for the gameLoop (commands mutate the scene); dropped if the queue
		// is full -- a command is cheap to retype.
		select {
		case s.cmdCh <- pendingCmd{text: m.Text, addr: addr}:
		default:
		}
	}
}

// join creates a player for a new addr and (re)sends the welcome. Resending is
// idempotent: a lost welcome is fixed by the client's next join retry. The
// player's identity comes from the world's hero for pid (its saved name, once
// names persist).
func (s *Server) join(key string, addr *net.UDPAddr, c *udpClient, pid core.PlayerID) *udpClient {
	if c == nil {
		p, in := newServerPlayer(spawnPos())
		isNew := world.AdoptHero(s.world, pid, p)
		c = &udpClient{addr: addr, player: p, input: in, newHero: isNew}
		c.lastSeen.Store(time.Now().UnixNano())

		s.mu.Lock()

		if s.hostHero == "" {
			s.hostHero = pid // first to join is the host (it dials in before discovery can find it)
		}

		s.clients[key] = c
		s.mu.Unlock()

		log.Printf("player %d joined (%s)", p.ID(), addr)

		// A new hero is held out of the world until it finishes creation (setName):
		// not spawned into the tree, not announced -- so teammates don't see a
		// nameless square while the player is naming. A returning hero enters now.
		if !isNew {
			s.addCh <- c

			s.logAll(i18n.Tf("hero.joined", p.Username()))
		}
	}

	s.mu.Lock()
	reality, seed := s.reality, s.seed
	s.mu.Unlock()

	pos := spawnPos()
	welcome := encodeFrame([]Msg{{
		T: msgWelcome, YourID: uint64(c.player.ID()), X: pos.X, Y: pos.Y,
		Seed: seed, New: c.newHero, Reality: uint8(reality),
	}})
	_, _ = s.conn.WriteToUDP(welcome, addr)

	return c
}

// setName commits the player's chosen hero name. For a new hero this is the
// moment they finish creation and actually enter the world: the player is spawned
// into the tree now, and the deferred "joined" line goes out with the real name.
func (s *Server) setName(c *udpClient, name string) {
	final := world.NameHero(s.world, c.player.HeroID(), c.player, name)

	if c.newHero {
		c.newHero = false

		s.addCh <- c // creation done: spawn into the world now

		s.logAll(i18n.Tf("hero.joined", final))

		// Tell this client the current reality: if the party moved while it was
		// still creating, its welcome's reality is stale and this corrects it.
		s.mu.Lock()
		r, seed := s.reality, s.seed
		s.mu.Unlock()

		_, _ = s.conn.WriteToUDP(
			encodeFrame([]Msg{{T: msgReality, Reality: uint8(r), Seed: seed}}), c.addr,
		)
	}
}
