package netcode

import (
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"osen/engine"
	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/level"
	"osen/examples/roguelike/internal/player"
)

// joinRetry is how often the client re-sends a join until a welcome arrives (UDP
// can drop either).
const joinRetry = 100 * time.Millisecond

// ClientGame embeds *engine.Engine (Draw/Layout inherited); Update is overridden
// to drain incoming messages and step the predicted local player before the
// normal tick. Spawning is driven by snapshots: an unknown id builds its node
// from Kind via the SpawnRegistry. The local player (known from the welcome) is
// predicted and reconciled; everything else is interpolated.
type ClientGame struct {
	*engine.Engine

	reg      *engine.SpawnRegistry
	playerID string // this client's persistent id, sent on join (maps to a Hero)
	localID  uint64
	joined   atomic.Bool // welcome received (dedups retries)
	entered  atomic.Bool // a reality is built + local player spawned (after creation)

	// Reality state, all on the Update goroutine. spawn* hold the welcome's reality
	// until creation finishes; reality/seed are the currently-built place (so a
	// resent reality message is ignored when it matches).
	spawnReality core.Reality
	spawnSeed    int64
	reality      core.Reality
	seed         int64

	spawned   map[uint64]engine.Node
	lastSeen  map[uint64]float64 // network id -> g.Now() of its last snapshot (see staleTimeout)
	despawned map[uint64]float64 // network id -> when it was despawned (see despawnMemory)
	local     *player.Player
	predict   inputPredictor
	log       *level.GameLog    // server log lines (joins/deaths/chat) render here
	menu      *level.PauseMenu  // gameplay input is blocked while it's open
	nameEntry *level.NameEntry  // first-connect hero-naming prompt
	chat      *level.Chat       // chat input; gameplay input is blocked while open
	commands  *level.CommandSet // suggestion-only set behind the chat's completion

	// historyFor maps a world id to its per-world command-recall buffer; bound to
	// the chat on the welcome, once the joined world's id is known.
	historyFor func(core.WorldIdentity) *core.CmdHistory

	disc      *level.DisconnectScreen // shown when the server goes silent
	lastRecv  atomic.Int64            // UnixNano of the last datagram (see disconnectTimeout)
	conn      net.Conn
	inCh      chan Msg
	outCh     chan Msg
	done      chan struct{} // closed by Close to stop writeLoop
	closeOnce sync.Once
}

// BuildClient connects to a co-op server at addr and returns the client game
// with its read/write goroutines running, but does not start an ebiten loop (the
// caller drives it; ebiten allows only one RunGame per process). toMenu is the
// pause menu's "Main Menu" action; reconnect rebuilds the client (the disconnect
// screen's "Reconnect"). Key bindings are expected to be set by the caller.
func BuildClient(
	addr string,
	historyFor func(core.WorldIdentity) *core.CmdHistory,
	toMenu, reconnect func(),
) (*ClientGame, error) {
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}

	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}

	eng := engine.NewEngine(level.ViewW, level.ViewH)
	eng.Network = engine.NewNetworkInterpolator(interpDelay)
	eng.Network.TeleportDist = teleportDist
	eng.Camera = engine.NewCamera(level.ViewW, level.ViewH)
	level.ApplyResolution(eng)         // carry the last-picked resolution into this session
	eng.Scenes.Goto(engine.NewScene()) // empty until the welcome builds the floor

	// Same pause menu + F3 debug as single-player, but pausable=false: a client
	// can't freeze the authoritative server, so the menu opens for settings/exit
	// without stopping the game.
	menu := level.NewPauseMenu(eng, false, toMenu)

	// Both overlays live in Persistent: the menu spans scenes, and the game log
	// must persist across floors *and* exist before the welcome (the server sends
	// the "joined" line before the welcome, so a per-floor log would miss it).
	gameLog := level.NewGameLog()

	eng.Scenes.Persistent.SetZIndex(1000)
	eng.Scenes.Persistent.AddChild(menu)
	eng.Scenes.Persistent.AddChild(gameLog)

	g := &ClientGame{
		Engine:     eng,
		reg:        ClientRegistry(),
		historyFor: historyFor,
		playerID:   string(core.LoadOrCreatePlayerIdentity()),
		spawned:    make(map[uint64]engine.Node),
		despawned:  make(map[uint64]float64),
		predict:    newInputPredictor(stepPlayer),
		log:        gameLog,
		menu:       menu,
		conn:       conn,
		inCh:       make(chan Msg, 256),
		outCh:      make(chan Msg, 64),
		done:       make(chan struct{}),
	}

	g.setupNameEntry(menu)
	g.setupChat(menu)

	// Disconnect overlay, added last so it draws on top of the menu/log/chat.
	// While it's up the menu yields, so Esc can't reopen the pause menu behind it.
	g.disc = level.NewDisconnectScreen(reconnect, toMenu)

	// Chat and the pause menu share physical keys (Enter, Escape) between
	// "open this" and "close that" -- e.g. selecting "Resume" (Enter) closes
	// the menu, and without the JustClosed half below that same Enter would
	// also satisfy chat's open trigger. IsOpen()||JustClosed() on both sides
	// (see setupChat's chat.SuppressWhile) makes each immune to which one's
	// Update happens to run first.
	menu.SuppressWhile(func() bool {
		return g.disc.IsShown() || g.chat.IsOpen() || g.chat.JustClosed()
	})
	eng.Scenes.Persistent.AddChild(g.disc)

	g.lastRecv.Store(time.Now().UnixNano()) // arm the silence clock from connect time

	go g.writeLoop()
	go g.readLoop()

	ebiten.SetWindowTitle("osen roguelike — co-op client")

	return g, nil
}

// Close tears down the client's network side: it stops writeLoop and closes the
// socket, which unblocks readLoop's Read (so it returns too). Idempotent. Called
// when the game is swapped out (reconnect, main menu, window close) so the old
// client's goroutines and UDP socket don't leak.
func (g *ClientGame) Close() {
	g.closeOnce.Do(func() {
		close(g.done)
		_ = g.conn.Close()
	})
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

	// Once joined, a long silence from the server means the connection dropped.
	// Show the disconnect overlay (fires once; Show is idempotent).
	if g.joined.Load() &&
		time.Now().UnixNano()-g.lastRecv.Load() > int64(disconnectTimeout) {
		g.disc.Show()
	}

	g.sweepStale()

	// Predict + send local input before the sim, so the camera rig and collision
	// see this frame's position.
	g.stepLocal(1.0 / float64(ebiten.TPS()))

	return g.Engine.Update()
}

// sweepStale drops a spawned entity that's gone quiet for staleTimeout -- a
// despawn resent for a few ticks (see server's queueDespawn) still relies on
// at least one of those getting through; this is the backstop for the rest,
// where all of them were lost. The local player is exempt (it drives its own
// lastSeen from nothing, since reconcileLocal never touches g.lastSeen). A
// OneShot (blood, telegraphs) is exempt too, implicitly: spawnRemote never adds
// it to g.spawned or g.lastSeen in the first place (it runs its own life and
// frees itself), so this loop never even sees it, no matter how long it lives.
func (g *ClientGame) sweepStale() {
	now := g.Now()

	for id := range g.spawned {
		if id == g.localID {
			continue
		}

		if now-g.lastSeen[id] > staleTimeout {
			// Don't rememberDespawn here: the entity may still be alive on the
			// server (its snapshots just aren't arriving), and a late one now
			// getting through must be allowed to re-spawn it, not get blocked as
			// a "resurrection" of something the server actually despawned.
			g.dropLocal(id)
		}
	}
}

// setupNameEntry builds the client-only character-creation scene shown to a new
// hero before it spawns into the world. Submitting ships the name to the server
// (which then spawns the authoritative player) and builds the local world.
// ponytail: setname has no ack/retry -- negligible loss on localhost/LAN.
func (g *ClientGame) setupNameEntry(menu *level.PauseMenu) {
	g.nameEntry = level.NewNameEntry(func(name string) {
		select {
		case g.outCh <- Msg{T: msgSetName, Name: name}:
		default:
		}

		g.enterReality(g.spawnReality, g.spawnSeed)
	})
	g.nameEntry.SuppressWhile(menu.IsOpen) // an open menu takes input priority over naming
	g.Scenes.Persistent.AddChild(g.nameEntry)
}

// setupChat builds the chat overlay and wires it in: a sent line ships to the
// server, which prefixes the sender's name and broadcasts it back as a log line
// (so it renders through the same msgLog path as joins/deaths). While open the
// chat captures the keyboard (core.InputCaptured) and pins the log history; it
// yields to an open menu or naming prompt.
func (g *ClientGame) setupChat(menu *level.PauseMenu) {
	g.chat = level.NewChat(func(text string) {
		// A slash-command is forwarded to the server (which runs it authoritatively
		// and replies privately); it is never echoed or sent as chat, so commands
		// stay out of the shared log.
		if level.IsCommand(text) {
			// Echo the command locally so you see what you just typed.
			if g.local != nil {
				name := g.local.Username()
				g.log.PushCommand(name, core.NameColor(name), text)
			}

			g.sendOut(Msg{T: msgCmd, Text: text})

			return
		}

		// Echo locally right away so the sender sees the line with no round-trip
		// gap; the server broadcasts it to everyone else (never back to us). The
		// name is coloured the same way every client colours it.
		if g.local != nil {
			name := g.local.Username()
			g.log.PushChat(name, core.NameColor(name), text)
		}

		g.sendOut(Msg{T: msgChat, Text: text})
	})
	// See the JustClosed doc comments on Chat/PauseMenu: Enter (and Escape)
	// closes/opens both, so the menu's JustClosed half here (mirrored by
	// chat's on menu.SuppressWhile once g.chat exists, below) keeps the two
	// immune to whichever one's Update happens to run first.
	g.chat.SuppressWhile(
		func() bool { return menu.IsOpen() || menu.JustClosed() || g.nameEntry.IsOpen() },
	)
	g.commands = level.DefaultCommands()
	g.chat.SuggestWith(g.completeCommand) // history is wired on the welcome (needs the world id)
	g.log.PinWhile(g.chat.IsOpen)
	core.InputCaptured = g.chat.IsOpen
	g.Scenes.Persistent.AddChild(g.chat)
}

// completeCommand drives the chat's ghost-text/Tab completion. The client
// doesn't dispatch (the server does), but it completes co-op commands locally:
// the context feeds /kick the live roster and this client's own name (which
// /kick's Suggest drops), so "/kick b" suggests a connected player that isn't you.
func (g *ClientGame) completeCommand(text string) string {
	return g.commands.Complete(text, level.CompletionContext{
		Mode:    level.ModeCoop,
		Players: g.playerNames,
		Self:    g.selfName(),
	})
}

// playerNames is the current roster of connected players' names, read off the
// spawned entities (players + local) for /kick's argument suggestions. Runs on
// the Update goroutine, same as the spawned map's writers.
func (g *ClientGame) playerNames() []string {
	var names []string

	for _, n := range g.spawned {
		if p, ok := n.(*player.Player); ok {
			if name := p.Username(); name != "" {
				names = append(names, name)
			}
		}
	}

	return names
}

// selfName is this client's own hero name (empty before the local player exists),
// so /kick's suggestions can leave it out.
func (g *ClientGame) selfName() string {
	if g.local == nil {
		return ""
	}

	return g.local.Username()
}

// sendOut queues a message for the write goroutine, dropping it if the buffer is
// full rather than stalling the Update loop.
func (g *ClientGame) sendOut(m Msg) {
	select {
	case g.outCh <- m:
	default:
	}
}

// stepLocal reads input, advances the prediction, moves the local player, and
// ships the command to the server.
func (g *ClientGame) stepLocal(dt float64) {
	if g.local == nil {
		return
	}

	// While the menu is open, block gameplay input (SP gets this for free via
	// Engine.Paused; co-op doesn't pause). Still push a zero command and send it,
	// so prediction stays continuous and the input keepalive keeps the connection
	// alive.
	var dx, dy float64

	// A dead player is a ghost: it still reads movement (it free-roams as a
	// spectator), just never attacks. Menu/naming overlays block all input.
	playing := !g.menu.IsOpen() && !g.nameEntry.IsOpen() && !g.chat.IsOpen() &&
		!g.disc.IsShown()
	if playing {
		dx, dy = player.MoveAxes()
	}

	attack := playing && !g.local.IsDead() && engine.IsActionJustPressed("attack")

	// Predict at the body's current speed (ghost vs living), matching the server.
	cmd := g.predict.Push(command{dx: dx, dy: dy, dt: dt, speed: g.local.MoveSpeed()})

	// While stopped (no input and not being knocked), hold the body exactly where
	// it is: tiny reconcile corrections would otherwise creep it backward against a
	// still background -- very visible. Only snap if the server has genuinely
	// repositioned it. While moving, use the smoothed position (the ease blends into
	// motion).
	stopped := dx == 0 && dy == 0 && !g.local.InKnockback()
	if stopped && g.predict.Position().Sub(g.local.Transform().Position).Length() <= holdSnap {
		g.predict.Seed(g.local.Transform().Position) // keep prediction on the held spot
	} else {
		g.local.Transform().Position = g.predict.RenderPosition()
	}

	// Resolve the prediction against solid statics (walls, and any future
	// rock/crate), matching the server -- otherwise the predicted body slides into
	// a wall each frame and the next snapshot snaps it back (jitter at the wall).
	// Re-seed so the predictor's replay/Push continue from the corrected position.
	if engine.ResolveStatic(g.Scenes.Root, g.local) {
		g.predict.Seed(g.local.Transform().Position)
	}

	// Swing locally for an immediate, body-following visual (server still does
	// the real hit). Same rule as single-player, run on the client.
	g.local.ClientControl(core.Normalize(engine.Vector2{X: dx, Y: dy}), attack, dt)

	select {
	case g.outCh <- Msg{T: msgInput, Seq: cmd.seq, DX: cmd.dx, DY: cmd.dy, Attack: attack}:
	default: // write goroutine busy; drop this frame's input rather than stall
	}
}

func (g *ClientGame) handleMsg(msg Msg) {
	switch msg.T {
	case msgWelcome:
		if g.joined.Load() {
			return // duplicate welcome from a retry
		}

		log.Printf("joined as player %d", msg.YourID)
		g.localID = msg.YourID
		g.joined.Store(true)
		g.spawnReality, g.spawnSeed = core.Reality(msg.Reality), msg.Seed

		// Bind command recall to this world (by its stable id, not the address), so
		// it survives reconnects and a renamed world.
		g.chat.WithHistory(g.historyFor(core.WorldIdentity(msg.WorldID)))

		if msg.New {
			g.nameEntry.Open() // create the hero first; entering waits for the name
		} else {
			g.enterReality(g.spawnReality, g.spawnSeed)
		}
	case msgSetName:
		// The server only sends setname to reject the chosen name (it's already
		// taken by another, possibly offline, hero). Re-open the prompt with the
		// error; we entered optimistically, but the overlay blocks input until a
		// free name is picked.
		g.nameEntry.Reject("name.taken")
	case msgReality:
		if g.entered.Load() { // only switch once we're actually in the world
			g.enterReality(core.Reality(msg.Reality), msg.Seed)
		}
	case msgSnap:
		if g.entered.Load() { // ignore until we're actually in the world
			g.applySnapshot(msg)
		}
	case msgDespawn:
		g.despawn(msg.ID)
	case msgLog:
		// g.log is a Persistent overlay built at startup, so a log line that
		// arrives before the welcome (e.g. your own "joined") still renders. A chat
		// line carries a sender name (coloured locally from it); a system line
		// (Name "") doesn't. Your own chat is echoed locally on send and the server
		// broadcasts it to everyone else, so you never receive your own back here.
		if msg.Name != "" {
			g.log.PushChat(msg.Name, core.NameColor(msg.Name), msg.Text)
		} else {
			g.log.Push(msg.Text, core.LogKind(msg.LogKind))
		}
	}
}

// enterReality (re)builds the client scene for reality r and spawns a fresh local
// player into it. It runs for the first reality (welcome, or after naming for a
// new hero) and on every later switch the server announces. Idempotent: a resent
// reality message that matches what's already built is ignored. Switching drops
// the old place's entities (peers/enemies re-spawn from the next snapshots).
func (g *ClientGame) enterReality(r core.Reality, seed int64) {
	if g.entered.Load() && r == g.reality && seed == g.seed {
		return // a resend of the place we're already in
	}

	g.spawned = map[uint64]engine.Node{}
	g.lastSeen = map[uint64]float64{}
	g.despawned = map[uint64]float64{}

	g.local = player.NewNet(true)
	g.local.SetNetworkID(
		engine.NodeID(g.localID),
	) // share the server's id, so others can parent to us

	g.Scenes.Goto(level.BuildClientReality(r, seed, g.Camera, g.local))
	g.predict.Seed(g.local.Transform().Position) // the builder placed it at the spawn
	g.spawned[g.localID] = g.local
	g.reality, g.seed = r, seed
	g.entered.Store(true)
}

func (g *ClientGame) applySnapshot(msg Msg) {
	if msg.ID == g.localID {
		g.reconcileLocal(msg)

		return
	}

	snap := msgSnapshot(msg)

	node, ok := g.spawned[msg.ID]
	if !ok {
		if g.recentlyDespawned(msg.ID) {
			return // a snapshot that lost the race with this id's despawn; don't resurrect it
		}

		node, ok = g.spawnRemote(msg, snap)
		if !ok {
			return
		}

		if node == nil {
			return // a one-shot: spawned and left to run its own life, not tracked
		}
	}

	g.lastSeen[msg.ID] = g.Now()
	g.Network.Receive(node.ID(), g.Now(), snap)

	// Teammate-only: apply the synced name (shown overhead) and spawn the visual
	// swing on the attack-counter edge (read from the raw snapshot, not the
	// interpolator, so the discrete pulse isn't smoothed).
	if p, ok := node.(*player.Player); ok {
		// Stays here, not in Player.ApplyNetworkSnapshot: that method only ever sees
		// the interpolator's smoothed snapshot, which would blur the attack-counter
		// edge ClientApplySwing needs. This one reads the raw per-message snap.
		p.SetUsername(snap.Strings["name"])
		p.ClientApplySwing(
			uint64(snap.Extra["atk"]),
			engine.Vector2{X: snap.Extra["fx"], Y: snap.Extra["fy"]},
		)
	}
}

// msgSnapshot rebuilds the self-describing Snapshot from the wire message. The
// node reads its own fields out of Extra/Strings, so the client never names them.
func msgSnapshot(m Msg) engine.Snapshot {
	return engine.Snapshot{
		Kind:    m.Kind,
		Pos:     engine.Vector2{X: m.X, Y: m.Y},
		Rot:     m.Rot,
		Extra:   m.Extra,
		Strings: m.Strings,
	}
}

// reconcileLocal corrects the predicted local player against the authoritative
// snapshot and syncs its HP/i-frame state for the HUD and blink.
func (g *ClientGame) reconcileLocal(msg Msg) {
	if g.local == nil {
		return
	}

	// Only update the predictor here; stepLocal owns the body transform every frame
	// (right after this drain), so it can hold a stopped body still instead of
	// letting a correction move it.
	g.predict.Reconcile(engine.Vector2{X: msg.X, Y: msg.Y}, uint64(msg.Extra["ack"]))
	g.local.ApplyNetHealth(int(msg.Extra["hp"]), msg.Extra["state"] != 0)
	g.local.ApplyNetStats(player.StatsFromExtra(msg.Extra))
	g.local.SetKnockback(msg.Extra["kb"] != 0)

	// Learn our own display name from the authoritative snapshot (covers a
	// returning hero, whose name lives on the server, not just one we just typed),
	// so the local chat echo prints under the right name.
	if name := msg.Strings["name"]; name != "" {
		g.local.SetUsername(name)
	}
}

// spawnRemote builds a node for a kind the registry knows, stamps it with the
// server's network id, seeds it from the spawn snapshot, and attaches it under
// its real parent (ParentID) -- so a child like blood follows its host the same
// way it does on the server. A OneShot node (blood, telegraphs) is then left to
// run and free itself: never interpolated or despawn-tracked, reported as
// (nil, true). A persistent node is tracked and interpolated, and returned.
// (nil, false) means an unknown kind.
func (g *ClientGame) spawnRemote(msg Msg, snap engine.Snapshot) (engine.Node, bool) {
	sync, ok := g.reg.Spawn(msg.Kind)
	if !ok {
		log.Println("unknown entity kind:", msg.Kind)

		return nil, false
	}

	parent, ok := g.parentFor(msg.ParentID)
	if !ok {
		// The node declares a parent we don't have (lost/reordered spawn). Drop it
		// rather than mis-place it at the root: a persistent node's next snapshot
		// re-spawns it once the parent is known; a one-shot is a rare missed visual.
		return nil, false
	}

	sync.SetNetworkID(engine.NodeID(msg.ID))

	// Everything spawned from a snapshot is a drawn-only client copy. Stamp it
	// remote here, once, so net constructors don't each reset the role (blood,
	// authoritative-by-design, has no SetRemote and stays server).
	if r, ok := sync.(interface{ SetRemote() }); ok {
		r.SetRemote()
	}

	sync.ApplyNetworkSnapshot(snap) // seed local position/params before Ready
	parent.AddChild(sync)

	// OneShot is a pure optimization: spawned once, runs its own deterministic
	// life, never re-synced or despawned -- so it isn't tracked or interpolated.
	// Its parenting came from ParentID above, exactly like a persistent node's.
	if _, oneShot := sync.(core.OneShot); oneShot {
		return nil, true
	}

	g.spawned[msg.ID] = sync
	g.Network.Register(sync)

	return sync, true
}

// parentFor resolves a snapshot's ParentID to the node to attach under. A zero
// parent is the scene root. A non-zero parent we don't have yet returns false,
// telling the caller to drop the spawn (don't mis-place a child at the root).
func (g *ClientGame) parentFor(parentID uint64) (engine.Node, bool) {
	if parentID == 0 {
		return g.Scenes.Current(), true
	}

	p, ok := g.spawned[parentID]

	return p, ok
}

// despawn handles a server-confirmed despawn message: the entity is really
// gone, so late/reordered snapshots for it must be blocked from resurrecting
// it (see recentlyDespawned).
func (g *ClientGame) despawn(serverID uint64) {
	// Remember it even if we never spawned it: a despawn can outrun a node's last
	// (or only) snapshot, and recentlyDespawned must still block that late spawn.
	g.rememberDespawn(serverID)
	g.dropLocal(serverID)
}

// dropLocal frees a locally-tracked entity without recording a despawn --
// used by sweepStale, where the entity might still be alive on the server (we
// just stopped hearing from it), so a snapshot arriving after this must be
// free to re-spawn it rather than get blocked as a late resurrection.
func (g *ClientGame) dropLocal(serverID uint64) {
	node, ok := g.spawned[serverID]
	if !ok {
		return
	}

	g.Network.Unregister(node.ID())
	node.QueueFree()
	delete(g.spawned, serverID)
	delete(g.lastSeen, serverID)
}

// rememberDespawn records a despawned network id and sweeps entries past the
// memory window. Network ids are never reused, so a stale entry can only ever
// cost a little memory, never block a real spawn.
func (g *ClientGame) rememberDespawn(id uint64) {
	now := g.Now()
	g.despawned[id] = now

	for old, at := range g.despawned {
		if now-at > despawnMemory {
			delete(g.despawned, old)
		}
	}
}

// recentlyDespawned reports whether id was despawned within the memory window --
// i.e. a snapshot for it now is a reordered straggler to be ignored.
func (g *ClientGame) recentlyDespawned(id uint64) bool {
	at, ok := g.despawned[id]

	return ok && g.Now()-at <= despawnMemory
}

// writeLoop sends inputs once in the world, re-sending a join until then. The
// retry keeps pinging through character creation too (a new hero sends no input
// while naming), so it doubles as the keepalive that stops the server timing out
// a player who is still being created.
func (g *ClientGame) writeLoop() {
	join := time.NewTicker(joinRetry)
	defer join.Stop()

	for {
		select {
		case <-g.done:
			return
		case msg, ok := <-g.outCh:
			if !ok {
				return
			}

			_, _ = g.conn.Write(encodeFrame([]Msg{msg}))
		case <-join.C:
			if !g.entered.Load() {
				_, _ = g.conn.Write(encodeFrame([]Msg{{T: msgJoin, PlayerID: g.playerID}}))
			}
		}
	}
}

func (g *ClientGame) readLoop() {
	buf := make([]byte, 2048)

	for {
		n, err := g.conn.Read(buf)
		if err != nil {
			return
		}

		g.lastRecv.Store(time.Now().UnixNano()) // any datagram resets the silence clock

		frame, err := decodeFrame(buf[:n])
		if err != nil {
			continue
		}

		for _, m := range frame {
			select {
			case g.inCh <- m:
			default: // Update goroutine behind; drop rather than block the reader
			}
		}
	}
}
