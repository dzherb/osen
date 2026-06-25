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

Or directly: `go run ./examples/roguelike/ -mode=sp|server|client [-addr=host:port]`.

For co-op: start one server, then two or more clients. Your player is the blue
square, peers are green.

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
  gameplay (the same `game.Player` / `Enemy` / floor as single-player) and is
  authoritative; clients render it — your player is predicted + reconciled, every
  other entity (teammates, enemies, projectiles) is interpolated. The floor
  layout is shared via a seed in the welcome, so every client lays out the same
  rooms. Players can **hit and knock each other back, but deal no damage**
  (friendly shove). Same pause menu (settings/exit, but never freezes the game)
  and F3 debug as single-player. Blood stays a client-only cosmetic.

## Layout

Gameplay lives in the `game` package (engine nodes); the co-op transport lives
alongside `main` in this directory.

### `game/` — gameplay (single-player + the shared world)

| File | What |
|------|------|
| `fsm.go` | generic `Machine[T]` / `State[T]` — the reusable state-machine mixin |
| `combat.go` | collision layers, `Health` (i-frames), `Hitbox`, `Damageable`, draw z-layers, `fillRect` |
| `player.go` | `Player` (FSM alive/dead), hearts HUD, i-frame blink |
| `enemy.go` | `Enemy` chassis + kinds (chaser/dasher/shooter) and their FSM states |
| `projectile.go` | shooter bullets (`layerEnemyShot`) |
| `blood.go` | blood particles |
| `room.go` | `Room` (environment subtree), walls, checkerboard floor, `CameraRig` |
| `floor.go` | floor generation; `NewFloor` (SP) + `BuildServerFloor` / `BuildClientFloor` (co-op, seed-shared layout) + `roomTracker` |
| `door.go` | room-transition trigger zones (`active` off on the client) |
| `minimap.go` | minimap HUD |
| `menu.go` | pause menu + Settings (controls / video) |
| `coop.go` | `Headless` flag, exported collision/speed constants, entity `Kind*` tags |
| `netreg.go` | `ClientRegistry()` — the one place mapping each kind tag to its client constructor, so the codec/server stay kind-agnostic |

Entities are net-role-aware: `AuthorityServer` (server / single-player) runs the
real logic; `AuthorityRemote` (client) renders from snapshots — `Player.auth`,
`Enemy.auth`, `Projectile.auth` gate this, with `New*` for the server/SP node and
`NewNet*` for the drawn-only client copy. The kind a node reports in
`NetworkSnapshot` is the only identifier; the codec and server stay kind-agnostic
(kind is an opaque string on the wire), so adding an entity is its constructors +
a `Kind` tag + one line in `ClientRegistry()` (`netreg.go`) — never the
transport. (No `init`/global registry: `gochecknoinits` is on in the linter.) The melee swing is **not** a networked
entity: each machine spawns the `Hitbox` as a child of the swinging player (so it
rides the body, exactly like single-player) — locally from input for your own
player, and from a synced attack counter (`Player.atkSeq`) for teammates. Only
the server's swing resolves hits (`Hitbox.auth`); a client swing is visual only.

### co-op net layer (`package main`)

| File | What |
|------|------|
| `main.go` | `-mode` entry point, input bindings, single-player setup |
| `codec.go` (`codec_test.go`) | binary wire format, self-contained per UDP datagram; kind-agnostic (kind is an opaque string), so adding an entity never touches it |
| `netcode.go` | `inputPredictor` (client prediction + reconciliation), `stepPlayer` movement rule |
| `server.go` | headless authoritative server (UDP, addr-demux, tick, broadcast + despawn diff); `netInput` feeds the wire into `game.Player` |
| `client.go` | ebiten client (join, build floor from seed, predict local player, spawn + interpolate everything else) |

## Key design decisions

- **Net-shaped from the start.** Gameplay runs through `Engine.Simulate`
  (headless-capable); entity state is flat numeric fields. Single-player is the
  same code with `AuthorityServer` locally, so co-op layers on without rewriting
  gameplay.
- **Floor / multiplayer model.** Every room lives in the tree at once at a
  distinct world offset; the engine simulates the whole floor each tick, so a
  server can update rooms with players in them with no special logic. Rooms stay
  isolated purely by being far apart in world space. "Current room" is a
  client-side camera concern (`player.room`); entities (player + enemies) sit at
  scene level in world space so z-index orders them together (corpses behind
  living bodies).
- **State machines for entities.** `Machine[T]` drives player (alive/dead) and
  enemies (idle / per-kind aggression / dead). States are gameplay-only;
  rendering (sprite/color) is a separate view layer that reads `fsm.Current()`,
  so the FSM never touches graphics and is a no-op on a headless server.
- **Headless server.** `game.Headless = true` makes the world constructors skip
  ebiten sprite/image creation, so the same nodes build the world on a server
  with no graphics context. The view layer already no-ops on a nil sprite.
- **Authoritative server, one player type.** The server runs the real
  `game.Player` (fed input off the wire instead of the keyboard, via
  `SetInput`), so enemy AI, doors, and combat work unchanged — there is no
  parallel "server player". Clients render: the local player is predicted +
  reconciled, everyone else is interpolated. Each entity carries an `auth` field
  so the same type simulates on the server and is drawn-only on the client.
- **Generic broadcast + despawn.** The server walks the tree each tick and
  snapshots every `AuthorityServer` `Synchronizable` (players, enemies,
  projectiles) — no per-type code. A despawn is sent for any id that was
  broadcast last tick but is gone now (a projectile that hit, a player who left).
  Corpses stay in the tree (dead state), so they don't despawn.
- **Swings are spawned, not synced.** The melee hitbox is a child of the player
  on every machine (rides the transform like single-player), triggered locally
  for your own player and by a synced attack counter for teammates — so it
  follows the body instead of floating where it spawned.
- **Wire codec** is binary and self-contained per datagram (a stream codec like
  gob desyncs on UDP loss/reorder). One uniform snap layout for every entity; the
  kind rides as an opaque length-prefixed string, so the transport knows nothing
  about gameplay types and a new entity never touches `codec.go`.

Known limitation: client prediction ignores walls, so the local player
rubber-bands slightly against a wall until the next server snapshot corrects it.

ponytail trade-offs worth knowing: enemy state crosses the wire as a single
lerped code (a one-frame colour flicker is possible at a transition); a teammate's
swing appears ~interp-delay + RTT late (authoritative pulse, no mispredict), while
your own swing is immediate; a dead local player can jitter if you hold a movement
key (predicted move vs. frozen server, corrected each snapshot).

## Not done yet (single-player)

Room clearing / locked doors, special rooms (shop, boss), ASCII room-template
interiors, items / pickups, progression between floors.
