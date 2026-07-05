# roguelike

A co-op melee dungeon crawler (Binding-of-Isaac-like) built on the `osen`
engine, used as a stress test of the engine on a full game. Single-player and
co-op share the same gameplay code. Likely to be extracted into its own
repository later.

## Run

```
make run-roguelike          # single-player (default)
make run-roguelike-server   # headless co-op server
make run-roguelike-client   # co-op client (connect to a server)
```

Or directly: `go run ./examples/roguelike/ -mode=menu|sp|server|client [-addr=host:port] [-world=name]`.

From the **main menu**: pick **Play** (single-player) or **Play Co-op → Host /
Join**. Play and Host then ask for a **world name** (the save to create/host).
The **first time you enter a world** (single-player or co-op) you're prompted to
name your hero; the name sticks for that world (and, in co-op, across
reconnects). Your player is the blue square, peers are green.

### Testing several clients on one machine

A client's identity is a `PlayerIdentity` stored once per machine (in
`os.UserConfigDir()/osen-roguelike/playerid`), so two clients on the same box
would share one hero. Override it per process to get distinct players:

```
OSEN_PLAYER_ID=alice go run ./examples/roguelike/ -mode=client
OSEN_PLAYER_ID=bob   go run ./examples/roguelike/ -mode=client
```

**Controls:** WASD / arrows move · `J` or LMB attack · `Q`/`E` zoom · `Esc`
pause menu (with a Settings page: key rebinding, fullscreen, resolution) · `F3`
debug overlay.

## What works

- **Single-player:** a floor of rooms (random-walk layout) connected by doors,
  a minimap, hearts HUD. Melee combat (swing hitbox, i-frames, knockback).
  Three enemy kinds — **chaser** (homes in), **dasher** (chases, then brakes and
  charges in a straight line), **shooter** (keeps range, fires projectiles).
  Dead bodies become corpses; blood particles on hits.
- **Co-op:** the whole game runs over the network. The server simulates the real
  gameplay (the same `player.Player` / `enemy.Enemy` / floor as single-player)
  and is authoritative; clients render it — your player is predicted +
  reconciled, every other entity (teammates, enemies, projectiles) is
  interpolated. The floor layout is shared via a seed in the welcome. Players can
  **hit and knock each other back, but deal no damage** (friendly shove). Same
  pause menu and F3 debug as single-player. Blood stays a client-only cosmetic.
- **World & identity:** a **world** is a save (in memory for now) holding the
  **heroes** — one persistent profile per player, keyed by a stable `PlayerIdentity`
  the client issues itself on first launch. The server maps a joining client to
  its hero, so a hero's name (and, later, appearance and meta-progression)
  survives reconnects. New heroes are named on first connect.

## Layout

```
internal/
  core/    — engine-only base: collision layers + z, Health (i-frames), Hitbox,
             Damageable/Hittable/Shovable, NetRole mixin, Machine[T]/State fsm,
             Collect/Root helpers, draw helpers, Kind* tags, Headless flag,
             PlayerIdentity + LoadOrCreatePlayerIdentity (self-issued client identity)
  player/  — Player node (alive/dead FSM, net methods, Identity), Stats (upgrades
             mutate it), hearts HUD, input axes, random name pool
  enemy/   — Enemy chassis + data-driven Kind table (chaser/dasher/shooter),
             projectile, blood particles
  level/   — the playfield: Room (walls/floor), floor generation
             (NewFloor / Build{Server,Client}Floor / roomTracker), Door,
             CameraRig, Minimap, GameLog, water puddles, PauseMenu, NameEntry
  world/   — the save container: World (heroes map) + Hero + AdoptHero
  netcode/ — codec (binary, self-contained per UDP datagram), inputPredictor +
             stepPlayer, ClientRegistry, headless Server, ebiten ClientGame
main.go    — flags + mode dispatch, input bindings, single-player setup
menu.go    — main menu (Play / Co-op / world-name entry)
```

Import graph (no cycles): `core ← player ← enemy ← level ← world ← netcode`;
`main` → everything. Entities talk to `core` only through interfaces
(`Damageable`, …), so splitting them never forms a cycle.

Entities are net-role-aware: `AuthorityServer` (server / single-player) runs the
real logic; `AuthorityRemote` (client) renders from snapshots — `core.NetRole`
gates this, with `New*` for the server/SP node and `NewNet*` for the drawn-only
client copy. The kind a node reports in `NetworkSnapshot` is the only identifier;
the codec and server stay kind-agnostic (kind is an opaque string on the wire),
so adding an entity is its constructors + a `Kind` tag + one line in
`netcode.ClientRegistry()` — never the transport. (No `init`/global registry:
`gochecknoinits` is on in the linter.) The melee swing is **not** a networked
entity: each machine spawns the `Hitbox` as a child of the swinging player (so it
rides the body, exactly like single-player) — locally from input for your own
player, and from a synced attack counter (`Player.atkSeq`) for teammates. Only
the server's swing resolves hits; a client swing is visual only.

## Key design decisions

- **Net-shaped from the start.** Gameplay runs through `Engine.Simulate`
  (headless-capable); entity state is flat numeric fields. Single-player is the
  same code with `AuthorityServer` locally, so co-op layers on without rewriting
  gameplay.
- **World vs. level.** A `world.World` is the save (heroes + future realities);
  the `level` package is the playfield it puts you in. Both the forest dungeon
  and the planned city are levels inside a world. Identity is split too: a
  persistent `Hero` (in the save) vs. the runtime `Player` node spawned from it —
  `AdoptHero` links them on join, the player carries its `Identity`.
- **Self-issued identity, no auth.** The client mints a random `PlayerIdentity`
  (`crypto/rand`, no UUID dep) and stores it; whoever holds it is that player.
  Fine for co-op among friends; add a server-issued secret if it ever goes
  public. `OSEN_PLAYER_ID` overrides it for local multi-client testing.
- **Floor / multiplayer model.** Every room lives in the tree at once at a
  distinct world offset; the engine simulates the whole floor each tick, so the
  server updates rooms with players in them with no special logic. "Current room"
  is a client-side camera concern; entities sit at scene level in world space so
  z-index orders them together (corpses behind living bodies).
- **State machines for entities.** `core.Machine[T]` drives player (alive/dead)
  and enemies (idle / per-kind aggression / dead). States are gameplay-only;
  rendering reads `fsm.Current()`, so the FSM never touches graphics and no-ops
  on a headless server.
- **Headless server.** `core.Headless = true` makes the world constructors skip
  ebiten sprite/image creation, so the same nodes build the world on a server
  with no graphics context.
- **Authoritative server, one player type.** The server runs the real
  `player.Player` (fed input off the wire via `SetInput`), so enemy AI, doors,
  and combat work unchanged — there is no parallel "server player".
- **Generic broadcast + despawn.** The server walks the tree each tick and
  snapshots every `AuthorityServer` `Synchronizable` — no per-type code. A
  despawn is sent for any id broadcast last tick but gone now. Corpses stay in
  the tree (dead state), so they don't despawn.
- **Wire codec** is binary and self-contained per datagram (a stream codec like
  gob desyncs on UDP loss/reorder). One uniform snap layout for every entity; the
  kind rides as an opaque length-prefixed string, so a new entity never touches
  `codec.go`.

### Units & scale (guide for new content)

Three **independent** knobs — never conflate them:

1. **World units** — the one true unit. Abstract and resolution-independent: the
   player is ~310 units tall (think "≈ 2 m" if you want a mental anchor). All
   geometry, positions, speeds, radii, and knockback are in world units. This is
   what you author gameplay and layout in.
2. **Camera** (`viewSpanY` + `deriveZoom` in `level/camera.go`) — how many world
   units tall the screen shows, i.e. on-screen size. Independent of pixel
   resolution: a bigger window is sharper, not more zoomed. This is the *only*
   place screen pixels enter.
3. **Art resolution** — a sprite's source PNG dimensions. Affects crispness only;
   it must **not** decide world size (see the sprite rule below).

**`core.Scale` is a migration constant, not a unit.** It converts the old
"on-screen px" numbers to world units (`= 310/64`). Policy:
- **New content: write raw world units.** Never `* core.Scale` in new code.
- **Phase it out opportunistically.** When you tune an existing `X * core.Scale`
  constant, replace it with its plain world value (e.g. `40 * core.Scale` → `194`).
  No big-bang pass — churn with no functional gain. Delete `Scale` when the last
  use is gone.

**Sprite rule — decouple world size from art resolution.** An art sprite gets an
explicit *world* size; its draw scale is `worldSize / artPx`. The player does
this: `spriteScale = spriteH / artH` (world height 310 ÷ art height). Then
redrawing the art at any resolution only changes `artH` — the world footprint,
collision, and layout are untouched.
- **Trap:** drawing at scale 1 (implicitly "1 art px = 1 world unit") couples
  world size to art resolution. The puddle does this on purpose (it's crisp and
  ~sprite-sized), so redrawing `puddle.png` larger *does* grow its world
  footprint. Fine while you're deliberately sizing it by eye; switch it to the
  `worldSize / artPx` rule once the size is settled.
- Procedural sprites (`core.SolidImage(worldSize, …)`) are already correct — the
  image is generated *at* the world size, so there's no art-resolution to couple to.

Known limitation: client prediction ignores walls, so the local player
rubber-bands slightly against a wall until the next server snapshot corrects it.

ponytail trade-offs worth knowing: enemy state crosses the wire as a single
lerped code (a one-frame colour flicker is possible at a transition); a teammate's
swing appears ~interp-delay + RTT late, while your own swing is immediate; a dead
local player can jitter if you hold a movement key.

## Not done yet

- **World:** saving to disk (everything is in RAM, so worlds don't persist or
  show up to "select"), the appearance constructor (heroes have a name only),
  the two realities (a **city** hub for meta-progression vs. the **forest** run,
  and city↔forest transitions / ghost spectating).
- **Single-player gameplay:** room clearing / locked doors, special rooms (shop,
  boss), ASCII room-template interiors, items / pickups, progression between
  floors.
