# osen

Go game engine wrapper over [ebiten](https://ebitengine.org/). Provides a
Godot-like scene tree, transform propagation, collision, picking, and optional
network interpolation.

Module: `osen`. Go 1.22+.

## Commands

```
make fmt         # gofmt + golines + gci (run before committing)
make lint        # golangci-lint
make build       # go build ./...
make test        # go test ./...
make run         # go run ./examples/showcase/
make run-platformer # go run ./examples/platformer/
make run-server  # go run ./examples/network/ -mode=server
make run-client  # go run ./examples/network/ -mode=client
```

**Always run `make fmt` then `make lint` before committing.** The CI will
reject unformatted code and lint errors.

## Assets

Binary assets (e.g. `*.png`, see `.gitattributes`) are stored via **git LFS** —
run `git lfs install` after cloning. Examples bake assets into the binary with
`//go:embed`; the engine reads them through `fs.FS` (LoadImage/LoadSound), so
`embed.FS` (shipping) and `os.DirFS` (dev/hot-reload) both work unchanged.

## Commit style

Use [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <subject>

<body>        # optional, wrap at 72 chars
```

**Types:** `feat` · `fix` · `refactor` · `test` · `docs` · `chore`

**Scope** is the package or area changed: `engine`, `collision`, `network`,
`examples`, `build`, etc. Omit when the change is truly cross-cutting.

**Subject:** imperative, lowercase, no trailing period, ≤ 72 chars total
including type and scope.

```
feat(engine): add Engine.Paused for scene-level pause
fix(collision): clear exited map after one frame
refactor(examples): remove PausableLevel, use Engine.Paused
test(engine): add testify tests for collision and network
docs(claude): add conventional commits rules
chore(build): add make test target
```

Breaking changes: add `!` after the type/scope and explain in the body.

## Tests

**Always cover new functionality and bug fixes with tests.** A feature ships
with tests for its behaviour; a bug fix ships with a test that fails before the
fix and passes after (so the regression can't come back). No new logic — and no
fix — lands untested unless it's genuinely untestable headless (ebiten
draw/input), in which case rely on the example integration run and say so.

Tests live alongside sources in `engine/` as `package engine` (white-box —
access to unexported helpers like `refreshTransforms`). Uses
`github.com/stretchr/testify` (`assert` + `require`).

Coverage:
- `math_test.go` — Vector2, Transform, RectShape, CircleShape, Rect
- `node_test.go` — BaseNode, UpdateTree, refreshTransforms, SceneManager,
  ExitTree cascade (bottom-up over a freed subtree), QueueAddChild (deferred
  attach, Ready next frame)
- `collision_test.go` — CollisionWorld (overlap/enter/exit/layer mask), PickingSystem
- `narrow_test.go` — SAT narrow-phase: circles/rotated boxes miss in AABB
  slack, overlap when bodies truly touch (circle-circle, circle-rect, OBB)
- `network_test.go` — SnapshotBuffer, SpawnRegistry, NetworkInterpolator
- `tilemap_test.go` — TileMapLayer At/SetTile/Fill, CellAt, visibleCells cull
- `camera_test.go` — Camera View/WorldToScreen/ScreenToWorld, round-trip, view seed
- `audio_test.go` — LoadSound WAV decode/resample, unsupported format, missing file
- `asset_test.go` — LoadImage PNG decode + errors, LoadFont parse + errors,
  AssetCache shares one image instance / one font source across sizes
- `loader_test.go` — AssetLoader progress/Done/Err, continues past a failed asset
- `tween_test.go` — Tween Float/Vec2, parallel vs Then sequencing, easing
  endpoints, Loop (never finishes), AutoFree, Call (on-finish, immediate, loops)
- `debug_test.go` — debugLabel: DebugInfoer override wins over Name+ID fallback
- `lighting_test.go` — lightFalloff (CPU reference for the shader), lightInView
  cull, collectLights (skip disabled/off-screen, clamp intensity, zoom scales
  radius)

Node types that need ebiten (Sprite, Draw) are not unit-tested here; rely on
the `examples/showcase` integration run (`make run`) for those.

## Architecture

```
engine/
  node.go       — Node interface, BaseNode, InitNode, Group; AddChild
                  (immediate) + QueueAddChild (deferred to post-update sweep,
                  the add-side mirror of QueueFree)
  tree.go       — UpdateTree / DrawTree / refreshTransforms
  scene.go      — Scene, SceneManager (Goto / Persistent)
  transform.go  — Transform (Apply / Unapply / Combine)
  vector.go     — Vector2
  collision.go  — Collidable, CollisionShape, CollisionWorld, CollisionState
  narrow.go     — SAT narrow-phase (satOverlap): exact circle/OBB test gating
                  the AABB broad phase, so circles/rotated boxes stop colliding
                  as bounding boxes. Detection only; physics Resolve still AABB
  physics.go    — Body (solid moving Collidable: velocity/gravity/static),
                  PhysicsWorld (Integrate gravity+velocity, Resolve AABB push-out)
  picking.go    — HoverState, PickingSystem, walkTopToBottom
  sprite.go     — Sprite (Image + Alpha opacity)
  animatedsprite.go — AnimatedSprite (embeds Sprite; []frames + fps, auto-cycle)
  label.go      — Label node + DrawText helper + DefaultFace (text/v2)
  shape.go      — Shape interface, RectShape, CircleShape
  input.go      — InputMap (action->keys/mouse buttons/gamepad), DefaultInput +
                  Bind/IsActionPressed/IsActionJustPressed/IsActionJustReleased
                  package helpers
  network.go    — Synchronizable, SnapshotBuffer, NetworkInterpolator
  tilemap.go    — TileSet (sheet slicing) + TileMapLayer (one node, []int grid,
                  culled draw; CellAt/At for game-side tile collision)
  camera.go     — Camera (Engine field, not a node): world->screen View applied
                  only during Draw; WorldToScreen/ScreenToWorld
  lighting.go   — Stardew-style 2D lighting (Godot CanvasModulate+Light2D-ish):
                  Light node (colour/radius/intensity/glow, parent to any node,
                  draws nothing) + LightLayer node (composites ambient darkness
                  + every visible Light over the frame). Place LightLayer above
                  the world and below the HUD in z; lights combine additively
                  and clamp. No shadows (occlusion left as a separate concern).
                  ONE Kage pass does everything in float: per-pixel analytic
                  falloff from light uniforms (max 32 on-screen, CPU-culled),
                  scene*light + glow, Hoskins-hash dither, single 8-bit quantize
                  at output. Deliberately NO intermediate lightmap texture: any
                  8-bit buffer holding the gradient (the old stamped-brush
                  design) re-quantizes it and bands/streaks no matter how it's
                  dithered (and sin() hashes die on pixel-scale coords)
  timer.go      — Timer node (NewTimer(dur, oneShot); poll IsFinished/TimeLeft,
                  Reset): one-shot delay or repeating cadence, no manual elapsed
  tween.go      — Tween node + EaseFunc curves: fluent builder (Float/Vec2 +
                  MoveTo/ScaleTo/FadeTo + Call on-finish hook), parallel tracks,
                  Then() to sequence, Loop/AutoFree, poll IsFinished
  audio.go      — Sound (decoded clip resource; LoadSound from any fs.FS) +
                  AudioPlayer node (autoplay/loop, Play/Stop + Pause/Resume for
                  music switching, poll IsPlaying/IsFinished/IsPaused) +
                  Sound.Play fire-and-forget; one lazy shared audio.Context;
                  global mixer (Master + named buses) via SetMasterVolume/
                  SetBusVolume, routed by Sound.Bus / AudioPlayer.Bus
  asset.go      — LoadImage/MustLoadImage (png/jpeg) + LoadFont/MustLoadFont
                  (ttf/otf -> text.Face) from any fs.FS + AssetCache (opt-in,
                  non-global; load-once-by-path for images, sounds, fonts)
  loader.go     — AssetLoader: background batch loading (Image/Sound/Font +
                  arbitrary Task) into an AssetCache; poll Progress/Done/Err
                  for a loading screen
  debug.go      — Engine.Debug overlay: FPS/TPS readout + per-node label
                  (DebugInfoer if implemented, else Name+ID), drawn in screen
                  space from Engine.Draw
  game.go       — Engine; Simulate (headless step) + Update (ebiten wrapper)
examples/
  lightlab/main.go   — isolated lighting harness: a flat checkerboard lit by one
                       LightLayer, no game to navigate. `go run ./examples/lightlab`
                       for a window, or `... out.png` to render one real-GPU frame
                       and exit (for eyeballing the gradient / banding)
  showcase/          — comprehensive feature demo, split by domain:
    main.go          — Engine bootstrap, res bundle, input bindings, embed
    hud.go           — LevelManager (hotkeys) + HUD overlay (persistent)
    levels.go        — the three levels + LoadingScene + tile ground +
                       newCoin (looping pulse Tween)
    player.go        — Player (Body: picking + drag + wall block), HealthBar,
                       Orbiter, CameraRig
    props.go         — Spawner (repeating Timer) + Spark (fade/grow death
                       Tween) + animated beacon
    audio.go         — procedural tone/pulseLoop sounds
  platformer/main.go — side-scroll physics demo: gravity, jump, pushable crate
  network/         — authoritative multiplayer demo (UDP):
    main.go        — message model (Msg), shared gameplay constants
    codec.go       — compact binary wire codec (1-byte tag + that type's fields);
                     self-contained per datagram (gob/stream codecs desync on UDP
                     loss/reorder). encodeFrame/decodeFrame batch a tick's messages
    server.go      — headless engine via Engine.Simulate over one UDP socket:
                     addr-demux read loop, join handshake, keepalive/timeout,
                     generic tick/broadcast over Synchronizable nodes (no per-type)
    client.go      — ebiten client over DialUDP; join-retry until welcome; spawns
                     peers from snapshots via SpawnRegistry
    netcode.go     — reusable client netcode kept out of the entities so they
                     read as game logic: inputPredictor (predict + seq/ack
                     reconcile) + deadReckoner (velocity extrapolation) + command
    player.go      — LocalPlayer (reads input, embeds inputPredictor; DebugInfo
                     shows ping/lag), RemotePlayer, ServerPlayer (authoritative),
                     Orbiter; stepPlayer is the shared movement rule
    crate.go       — Crate: one node, server-physics vs client-decoration by
                     Authority; client embeds deadReckoner (crateLead tuning)
    netsim.go      — Conditioner (latency/jitter/loss presets) + NetHUD
                     (F3 toggles engine.Debug, like the showcase)
    reconcile_test.go — stepPlayer + inputPredictor (replay/reorder/converge) +
                     deadReckoner
    codec_test.go  — binary codec round-trip (all message types, both snap
                     kinds), snapshot batching, truncated/unknown-tag rejection
```

### Key design choices

- **InitNode generic** — every constructor calls `InitNode(&T{...})` to wire
  the `self` pointer so `BaseNode`'s traversal dispatches to the concrete
  type's overridden hooks (Ready/Update/Draw/ExitTree). Required for all
  custom node types.

- **Two-pass update** — `Engine.Simulate` runs `UpdateTree` (game logic, all
  local transforms settled), `Physics.Integrate` (gravity/velocity), then
  `refreshTransforms` (one top-down sweep), then collision detect, then
  `Physics.Resolve` (push-out, re-sweep if it moved anything). Draw reads the
  refreshed `globalCache`. This eliminates one-frame lag. `Simulate` has no
  ebiten dependency, so a headless server can run the same node tree;
  `Engine.Update` is the ebiten wrapper that adds cursor picking and network
  interpolation on top.

- **Physics is opt-in** — `Engine.Physics` is nil by default (like
  `Engine.Network`); `Simulate` skips Integrate/Resolve unless the game assigns
  a `PhysicsWorld`. Collision detection (overlap/enter/exit) is always on; only
  gravity + push-out are gated. A `Body` is a Collidable with a `RigidBody`
  mixin (velocity/gravity/static); custom node types become bodies by embedding
  `RigidBody` + implementing `Collidable`, mirroring how `CollisionState`/
  `HoverState` are embedded.

- **Camera applied at draw only** — the tree stays in world space so logic,
  collision, and picking are camera-independent (and follow code can't form a
  feedback loop reading its own view-space position). `Engine.Draw` re-seeds
  `refreshTransforms` with `Camera.View()`, draws, then restores the world
  cache; picking converts the cursor back with `ScreenToWorld`. Existing
  `Draw` methods need no changes — they read `GlobalTransform`, which is
  screen space for the duration of `DrawTree`.

- **Poll over callback** — `HoverState` and `CollisionState` are embedded
  mixins; nodes query `IsHovered()`, `JustPressed()`, `JustEntered()` from
  their own `Update`. No callback interfaces to implement.

- **Systems walk the tree each frame** — `CollisionWorld.Step` and
  `PickingSystem.Update` collect collidables on the fly. No
  Register/Unregister. A node participates as long as it is in the tree.

- **Persistent bucket** — `SceneManager.Persistent` survives scene changes.
  Attach global managers (audio, input, HUD) there, never to the current
  scene.

## Adding a new node type

```go
type MyNode struct {
    engine.BaseNode
    // typed fields only, no `any`
}

func NewMyNode() *MyNode {
    return engine.InitNode(&MyNode{})
}

func (n *MyNode) Update(dt float64) { /* game logic */ }
func (n *MyNode) Draw(screen *ebiten.Image) { /* drawing */ }
```

Override only the hooks you need; the rest default to no-ops in `BaseNode`.

## graphify

This project has a knowledge graph at graphify-out/ with god nodes, community structure, and cross-file relationships.

Rules:
- For codebase questions, first run `graphify query "<question>"` when graphify-out/graph.json exists. Use `graphify path "<A>" "<B>"` for relationships and `graphify explain "<concept>"` for focused concepts. These return a scoped subgraph, usually much smaller than GRAPH_REPORT.md or raw grep output.
- If graphify-out/wiki/index.md exists, use it for broad navigation instead of raw source browsing.
- Read graphify-out/GRAPH_REPORT.md only for broad architecture review or when query/path/explain do not surface enough context.
- After modifying code, run `graphify update .` to keep the graph current (AST-only, no API cost).
