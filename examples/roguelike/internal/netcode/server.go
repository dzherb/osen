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
	newHero  bool         // hero was created on this join -> welcome asks for a name
}

// Server runs the floor headless over one UDP socket: a read loop demultiplexes
// datagrams by source address, the gameLoop ticks Simulate and broadcasts. The
// game itself (players, enemies, rooms, projectiles) is the real gameplay
// package -- the server is authoritative and owns no per-object logic, it only
// routes input, ticks, and broadcasts every server-owned Synchronizable node.
type Server struct {
	eng   *engine.Engine
	peers *peers // client roster + UDP transport (the one place that reaches clients)
	addCh chan *udpClient
	world *world.World // the save: holds the heroes joined clients map to

	// The reality director (shared with single-player) drives city<->forest from
	// the Persistent bucket. realityResend is gameLoop-owned; reality + seed mirror
	// the director's current place under mu because the read loop reads them for
	// the welcome (the director updates the mirror via serverHost.OnSwitch).
	director      *level.RealityDirector
	host          *serverHost  // level.RealityHost adapter (reality lifecycle)
	log           serverLog    // level.Log adapter, for broadcasts from server code
	realityResend int          // ticks left to re-broadcast the active reality (UDP reliability)
	reality       core.Reality // mu
	seed          int64        // mu: current forest seed, shared in welcome/reality

	commands *level.CommandSet // slash-commands; gated by world.CommandsEnabled
	cmdCh    chan pendingCmd   // commands queued by the read loop, run on the gameLoop

	mu sync.Mutex // guards the reality + seed mirror only; the roster locks in peers

	lastIDs   map[uint64]bool // persistent ids broadcast last tick, for despawn diffing
	announced map[uint64]bool // one-shot ids already sent, so each births exactly once

	// pendingDespawn is id -> ticks left to resend its despawn (UDP reliability,
	// same idea as realityResend). Every source of despawn (kick, timeout, an
	// entity vanishing from the tree) funnels through queueDespawn instead of
	// sending once.
	pendingDespawn map[uint64]int

	// Delta broadcast: only a snap that changed since we last sent it goes out, so
	// a scene full of resting pickups doesn't re-flood every tick. lastSnap is the
	// last frame we sent per id; tick drives the phased keepalive; fullResync forces
	// one complete send (a join, where the newcomer needs every idle object).
	lastSnap   map[uint64]Msg
	tick       uint64
	fullResync bool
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

// despawnResends spreads a despawn over a few ticks so a dropped datagram
// doesn't strand a client with a dead entity forever (mirrors realityResends).
const despawnResends = 6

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
		eng:            eng,
		peers:          newPeers(conn),
		addCh:          make(chan *udpClient, 16),
		world:          world.NewWorld(worldName),
		reality:        core.City,
		seed:           time.Now().UnixNano(),
		commands:       level.DefaultCommands(),
		cmdCh:          make(chan pendingCmd, 16),
		lastIDs:        make(map[uint64]bool),
		announced:      make(map[uint64]bool),
		lastSnap:       make(map[uint64]Msg),
		pendingDespawn: make(map[uint64]int),
	}

	// Everyone starts in the city hub; the forest is generated when the party
	// gathers at the gate. The same director runs single-player -- only the host
	// (a serverHost: broadcasts switches, builds headless scenes) differs.
	s.host = &serverHost{s: s}
	s.log = serverLog{peers: s.peers}
	s.director = level.NewRealityDirector(eng, s.host, s.log)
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
		s.drainCommands() // run queued slash-commands here, where scene mutation is safe
		s.eng.Simulate(dt)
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

	s.peers.sendAll([]Msg{{T: msgReality, Reality: uint8(r), Seed: seed}})
}

// serverHost adapts the co-op server to level.RealityHost: the shared reality
// director carries the spawned players, builds headless scenes, and broadcasts
// each switch (mirroring reality+seed for the welcome). Log lines are a separate
// concern -- see serverLog.
type serverHost struct{ s *Server }

func (h *serverHost) Players() []*player.Player { return h.s.peers.spawnedPlayers() }

func (h *serverHost) BuildScene(
	r core.Reality, seed int64, players []*player.Player,
) (*engine.Scene, *level.ForestGate) {
	scene, gate := level.BuildAuthoritativeReality(r, seed, players)

	// One DeathWatcher per player, same as single-player: it edge-detects death
	// in Simulate and announces via the Log below. No combat in the safe city, so
	// forest-only. (A client that joins mid-forest is a ghost until the next city
	// return rebuilds the forest with it in the party, and gets a watcher then.)
	if r == core.Forest {
		for _, p := range players {
			scene.AddChild(level.NewDeathWatcher(p, h.s.log))
		}
	}

	return scene, gate
}

// serverLog is the co-op level.Log: Broadcast hits every client, To sends a
// personal line to one player's socket, ToOthers broadcasts to everyone but that
// player (the seam that gives the victim its personal "You died" in place of the
// global line). It depends only on peers -- the roster that turns a player into
// its socket and delivers the frame -- never on the whole Server.
type serverLog struct{ peers *peers }

func (l serverLog) Broadcast(text string, kind core.LogKind) {
	l.peers.sendAll(logFrame(text, kind))
}

func (l serverLog) To(p *player.Player, text string, kind core.LogKind) {
	if addr, ok := l.peers.addrOf(p); ok {
		l.peers.sendTo(addr, logFrame(text, kind))
	}
}

func (l serverLog) ToOthers(p *player.Player, text string, kind core.LogKind) {
	if addr, ok := l.peers.addrOf(p); ok {
		l.peers.sendExcept(addr, logFrame(text, kind))
	}
}

func (h *serverHost) OnSwitch(r core.Reality, seed int64) {
	h.s.mu.Lock()
	h.s.reality, h.s.seed = r, seed
	h.s.mu.Unlock()

	h.s.realityResend = realityResends
	h.s.peers.sendAll([]Msg{{T: msgReality, Reality: uint8(r), Seed: seed}})
}

// chatExcept broadcasts a chat line to every client but the sender, who already
// echoed it locally on send (so there's no send->server->back round-trip gap).
// The name travels with the body; each client colours it from the name itself.
// Same "everyone but one" routing as a personal log line's ToOthers, only the
// frame carries a name -- so it shares peers.sendExcept but stays its own entry.
func (s *Server) chatExcept(sender *net.UDPAddr, name, body string) {
	s.peers.sendExcept(
		sender,
		[]Msg{{T: msgLog, Text: body, LogKind: uint8(core.LogGlobal), Name: name}},
	)
}

func logFrame(text string, kind core.LogKind) []Msg {
	return []Msg{{T: msgLog, Text: text, LogKind: uint8(kind)}}
}

// drainJoins attaches newly joined players in the gameLoop so it can't race
// Simulate. Joining mid-run (the forest) drops you in as a spectator ghost until
// the next city return revives the party -- and only that rebuild gives the
// ghost a DeathWatcher, so the mid-forest join is never reported as a death (the
// join is logged instead). Reality is read here on the gameLoop goroutine, the
// only one that writes it.
func (s *Server) drainJoins() {
	for {
		select {
		case c := <-s.addCh:
			s.eng.Scenes.Current().AddChild(c.player)
			s.fullResync = true // the newcomer needs a full snapshot, idle objects included

			if s.reality == core.Forest {
				c.player.EnterGhost()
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
			caller := ""
			if me := s.peers.get(pc.addr.String()); me != nil {
				caller = me.player.Username()
			}

			s.commands.Dispatch(
				pc.text,
				s.world.CommandsEnabled,
				level.CommandContext{
					Mode:     level.ModeCoop,
					Director: s.director,
					Caller:   caller,
					Reply:    func(line string) { s.peers.sendTo(pc.addr, logFrame(line, core.LogPersonal)) },
					Kick:     func(target string) { s.kick(pc.addr, target) },
				},
			)
		default:
			return
		}
	}
}

// kick drops the player(s) named target at the request of the client at
// requester. Host-only: whoever holds the host hero (first to join) may kick.
// It's a disconnect, not a ban -- the kicked client hits its DisconnectScreen
// and may rejoin. Runs on the gameLoop goroutine (via a queued command), so
// QueueFree and the broadcasts are safe. Failures reply privately to the caller;
// a success is the shared "was kicked" line, so no personal echo is needed.
func (s *Server) kick(requester *net.UDPAddr, target string) {
	reply := func(line string) { s.peers.sendTo(requester, logFrame(line, core.LogPersonal)) }

	key := requester.String()

	me := s.peers.get(key)
	if me == nil || me.player.Identity() != s.peers.host() {
		reply(i18n.T("hero.kick_host_only"))

		return
	}

	gone := s.peers.removeByName(target, key)
	if len(gone) == 0 {
		// removeByName skipped the caller, so a target that only matches the host's
		// own name lands here -- report the real reason instead of "not found".
		if core.SameName(me.player.Username(), target) {
			reply(i18n.T("hero.kick_self"))

			return
		}

		reply(i18n.Tf("hero.kick_not_found", target))

		return
	}

	for _, c := range gone {
		c.player.QueueFree()
		s.queueDespawn(uint64(c.player.NetworkID()))
		s.log.Broadcast(i18n.Tf("hero.kicked", c.player.Username()), core.LogGlobal)
		log.Printf("player %d kicked by host", c.player.ID())
	}
}

func (s *Server) timeoutClients(now time.Time) {
	for _, c := range s.peers.timedOut(now, clientTimeout) {
		c.player.QueueFree()
		log.Printf("player %d timed out", c.player.ID())
		s.queueDespawn(uint64(c.player.NetworkID()))

		// Only announce a leave for a player who was announced joining -- a hero
		// that disconnected mid-naming was never named, so it leaves silently.
		if name := c.player.Username(); name != "" {
			s.log.Broadcast(i18n.Tf("hero.left", name), core.LogGlobal)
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
	s.tick++

	if s.fullResync {
		s.lastSnap = make(map[uint64]Msg) // next send treats every snap as changed
		s.fullResync = false
	}

	sc := snapCollector{
		cur:       map[uint64]bool{},
		seen:      map[uint64]bool{},
		announced: s.announced,
	}
	sc.walk(s.eng.Scenes.Root)

	s.announced = sc.seen // forget one-shots that have since expired

	snaps := sc.oneShots
	for _, m := range sc.persist {
		if s.snapChanged(m) || s.refreshDue(m.ID) {
			snaps = append(snaps, m)
			s.lastSnap[m.ID] = m
		}
	}

	for id := range s.lastIDs {
		if !sc.cur[id] {
			s.queueDespawn(id)
			delete(s.lastSnap, id)
		}
	}

	s.lastIDs = sc.cur

	for id, left := range s.pendingDespawn {
		snaps = append(snaps, Msg{T: msgDespawn, ID: id})

		if left--; left <= 0 {
			delete(s.pendingDespawn, id)
		} else {
			s.pendingDespawn[id] = left
		}
	}

	if len(snaps) > 0 {
		s.peers.sendAll(snaps)
	}
}

// queueDespawn (re)arms id to be sent as a despawn for the next despawnResends
// ticks. Kick, timeout, and an entity vanishing from the tree all funnel
// through here instead of sending once, so a lost datagram can't strand a
// client with a dead entity forever.
func (s *Server) queueDespawn(id uint64) {
	s.pendingDespawn[id] = despawnResends
}

// snapRefreshTicks is how often an unchanged snap is re-sent anyway (once per
// second at tickRate), phased by id so idle objects don't all resend at once.
const snapRefreshTicks = tickRate

// snapChanged reports whether m differs from the snap we last sent for its id --
// position, rotation, or any synced Extra/Strings field. So an enemy that holds
// its ground but switches attack state still counts as changed, while a resting
// pickup that reports the same fields is skipped. A never-sent id is changed.
func (s *Server) snapChanged(m Msg) bool {
	prev, ok := s.lastSnap[m.ID]

	return !ok || !prev.Equal(m)
}

// refreshDue forces an unchanged snap back onto the wire periodically, so a
// dropped delta can't strand a client on a stale state forever. tick+id staggers
// the phase, spreading resends across the window instead of re-flooding every
// idle object on the same tick.
func (s *Server) refreshDue(id uint64) bool {
	return (s.tick+id)%snapRefreshTicks == 0
}

// snapCollector walks the tree once, turning every server-authority
// Synchronizable into a generic snap message. It's wholly type-agnostic: a node
// reports its own Kind + Extra/Strings, so adding an entity touches the registry
// and the entity, never this code.
type snapCollector struct {
	oneShots  []Msg           // fire-and-forget births, sent once (deduped via announced)
	persist   []Msg           // persistent snaps, subject to the delta filter in broadcast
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
				sc.oneShots = append(sc.oneShots, snapMsg(sync))
			}
		} else {
			sc.cur[id] = true
			sc.persist = append(sc.persist, snapMsg(sync))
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

func (s *Server) readLoop() {
	buf := make([]byte, 2048)

	for {
		n, addr, err := s.peers.conn.ReadFromUDP(buf)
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
	c := s.peers.get(key)

	for _, m := range msgs {
		if m.T == msgJoin { // the only message that creates/reassigns the client
			c = s.join(key, addr, c, core.PlayerIdentity(m.PlayerID))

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
func (s *Server) join(
	key string,
	addr *net.UDPAddr,
	c *udpClient,
	pid core.PlayerIdentity,
) *udpClient {
	if c == nil {
		p, in := newServerPlayer(spawnPos())
		isNew := world.AdoptHero(s.world, pid, p)
		c = &udpClient{addr: addr, player: p, input: in, newHero: isNew}
		c.lastSeen.Store(time.Now().UnixNano())

		s.peers.add(key, c, pid)

		log.Printf("player %d joined (%s)", p.ID(), addr)

		// A new hero is held out of the world until it finishes creation (setName):
		// not spawned into the tree, not announced -- so teammates don't see a
		// nameless square while the player is naming. A returning hero enters now.
		if !isNew {
			s.addCh <- c

			s.log.Broadcast(i18n.Tf("hero.joined", p.Username()), core.LogGlobal)
		}
	}

	s.mu.Lock()
	reality, seed := s.reality, s.seed
	s.mu.Unlock()

	pos := spawnPos()
	s.peers.sendTo(addr, []Msg{{
		T: msgWelcome, YourID: uint64(c.player.ID()), X: pos.X, Y: pos.Y,
		Seed: seed, New: c.newHero, Reality: uint8(reality),
		WorldID: string(s.world.ID),
	}})

	return c
}

// setName commits the player's chosen hero name. For a new hero this is the
// moment they finish creation and actually enter the world: the player is spawned
// into the tree now, and the deferred "joined" line goes out with the real name.
func (s *Server) setName(c *udpClient, name string) {
	final, ok := world.NameHero(s.world, c.player.Identity(), c.player, name)
	if !ok {
		// Name already belongs to another (possibly offline) hero. Bounce an empty
		// setname back: the client reads it as "rejected" and re-opens its prompt.
		s.peers.sendTo(c.addr, []Msg{{T: msgSetName}})

		return
	}

	if c.newHero {
		c.newHero = false

		s.addCh <- c // creation done: spawn into the world now

		s.log.Broadcast(i18n.Tf("hero.joined", final), core.LogGlobal)

		// Tell this client the current reality: if the party moved while it was
		// still creating, its welcome's reality is stale and this corrects it.
		s.mu.Lock()
		r, seed := s.reality, s.seed
		s.mu.Unlock()

		s.peers.sendTo(c.addr, []Msg{{T: msgReality, Reality: uint8(r), Seed: seed}})
	}
}
