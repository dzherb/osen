# roguelike

A co-op melee dungeon crawler (Binding-of-Isaac-like) built on the `osen`
engine, used as a stress test of the engine on a full game. Single-player works
today; co-op is being built in stages. Likely to be extracted into its own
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
- **Co-op — stage 1:** players sync on a shared arena, server-authoritative with
  client-side prediction. No enemies / projectiles / room transitions over the
  network yet (later stages).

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
| `floor.go` | floor generation, `NewFloor`, door wiring, enemy spawn |
| `door.go` | room-transition trigger zones |
| `minimap.go` | minimap HUD |
| `menu.go` | pause menu + Settings (controls / video) |
| `coop.go` | `Headless` flag, exported constants, `NewStartRoom` (for co-op) |

### co-op net layer (`package main`)

| File | What |
|------|------|
| `main.go` | `-mode` entry point, input bindings, single-player setup |
| `codec.go` (`codec_test.go`) | binary wire format, self-contained per UDP datagram |
| `netcode.go` | `inputPredictor` (client prediction + reconciliation) |
| `server.go` | headless authoritative server (UDP, addr-demux, tick + broadcast) |
| `client.go` | ebiten client (join, spawn peers, interpolate, follow camera) |
| `netplayer.go` | `ServerPlayer` / `LocalPlayer` / `RemotePlayer` |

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
- **Authoritative server.** Server simulates; clients render. The local player
  is predicted and reconciled against server snapshots; peers are interpolated.
  Wire codec is binary and self-contained per datagram (a stream codec like gob
  desyncs on UDP loss/reorder).

## Co-op roadmap

1. **Player sync** — done (this is stage 1).
2. **Enemies** — sync as `AuthorityRemote` nodes (interpolated; a state code in
   the snapshot drives color); spawned on clients via the `SpawnRegistry`.
3. **Projectiles** — sync; blood stays a client-only cosmetic.
4. **Room transitions / multiple rooms** with several players; despawn corpses.

Known stage-1 limitation: client prediction ignores walls, so the local player
rubber-bands slightly against a wall until the next server snapshot corrects it.

## Not done yet (single-player)

Room clearing / locked doors, special rooms (shop, boss), ASCII room-template
interiors, items / pickups, progression between floors.
