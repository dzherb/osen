package engine

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/mp3"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"
)

// AudioSampleRate is the rate the one shared audio.Context runs at; decoders
// resample every clip to it so streams mix regardless of their source rate.
// Procedurally generated PCM (see NewSoundFromPCM) must use this rate.
const AudioSampleRate = 48000

// ebiten allows exactly one audio.Context per process, so the engine owns it.
// It is created lazily on first playback (not at import) so a headless build
// that loads sounds but never plays -- or never touches audio at all, like the
// network server -- opens no audio device.
var (
	audioOnce sync.Once      //nolint:gochecknoglobals
	audioCtx  *audio.Context //nolint:gochecknoglobals
)

func audioContext() *audio.Context {
	audioOnce.Do(func() { audioCtx = audio.NewContext(AudioSampleRate) })

	return audioCtx
}

// audioMix is the global volume mixer: a Master gain plus named buses -- the
// volume-only analog of Godot's audio buses (no effects). Every sound is scaled
// by its bus and by Master, so one call controls a whole category:
//
//	engine.SetBusVolume("music", 0.5)
//	engine.SetMasterVolume(0.8)
//
// A sound's bus is its Sound.Bus / AudioPlayer.Bus field; the empty bus and any
// unknown name count as volume 1 (Master still applies). Changes take effect on
// AudioPlayer nodes live (re-applied each Update) and on SFX triggered after the
// change; an already-playing fire-and-forget SFX keeps its volume.
var audioMix = mixer{master: 1, buses: map[string]float64{}} //nolint:gochecknoglobals

type mixer struct {
	mu     sync.RWMutex
	master float64
	buses  map[string]float64
}

// SetMasterVolume sets the global gain applied to every sound, clamped to [0,1].
func SetMasterVolume(v float64) {
	audioMix.mu.Lock()
	audioMix.master = clamp01(v)
	audioMix.mu.Unlock()
}

func MasterVolume() float64 {
	audioMix.mu.RLock()
	defer audioMix.mu.RUnlock()

	return audioMix.master
}

// SetBusVolume sets the gain for a named bus (e.g. "music", "sfx"), clamped to
// [0,1]. Sounds route to a bus via their Bus field.
func SetBusVolume(bus string, v float64) {
	audioMix.mu.Lock()
	audioMix.buses[bus] = clamp01(v)
	audioMix.mu.Unlock()
}

// BusVolume returns a bus's gain; an unset bus reports 1.
func BusVolume(bus string) float64 {
	audioMix.mu.RLock()
	defer audioMix.mu.RUnlock()

	if v, ok := audioMix.buses[bus]; ok {
		return v
	}

	return 1
}

// busGain is master * bus -- the factor applied on top of a sound's own volume.
func busGain(bus string) float64 {
	audioMix.mu.RLock()
	defer audioMix.mu.RUnlock()

	g := audioMix.master
	if v, ok := audioMix.buses[bus]; ok {
		g *= v
	}

	return g
}

// Sound is a decoded, replayable audio clip -- the resource (like TileSet or an
// *ebiten.Image), separate from playback. Load it once, then fire one-shot SFX
// with Play, or drive looping/controllable playback through an AudioPlayer node.
type Sound struct {
	Bus string // mixer bus this clip plays on ("" = Master only)

	pcm []byte // 16-bit LE stereo PCM at AudioSampleRate
}

// LoadSound decodes an .ogg, .mp3, or .wav file from any fs.FS (an embed.FS or
// os.DirFS) into a Sound, resampling to the engine's rate. It needs no audio
// context, so it is safe to call on a headless build. Format is chosen by the
// file extension.
func LoadSound(fsys fs.FS, name string) (*Sound, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}

	defer func() { _ = f.Close() }()

	var stream io.Reader

	switch ext := strings.ToLower(path.Ext(name)); ext {
	case ".ogg":
		stream, err = vorbis.DecodeWithSampleRate(AudioSampleRate, f)
	case ".mp3":
		stream, err = mp3.DecodeWithSampleRate(AudioSampleRate, f)
	case ".wav":
		stream, err = wav.DecodeWithSampleRate(AudioSampleRate, f)
	default:
		return nil, fmt.Errorf("osen: unsupported audio format %q", ext)
	}

	if err != nil {
		return nil, err
	}

	pcm, err := io.ReadAll(stream)
	if err != nil {
		return nil, err
	}

	return &Sound{pcm: pcm}, nil
}

// NewSoundFromPCM wraps raw PCM bytes as a Sound, for procedurally generated or
// streamed audio -- the counterpart to building an *ebiten.Image by hand. The
// bytes must be 16-bit little-endian stereo samples at AudioSampleRate, the
// format ebiten players consume.
func NewSoundFromPCM(pcm []byte) *Sound { return &Sound{pcm: pcm} }

// Play fires the clip once, fire-and-forget, at full volume -- the simplest path
// for a UI click or a hit SFX. The context keeps the playback alive until it
// ends, so the caller keeps no handle. For looping or stoppable playback, use an
// AudioPlayer node instead.
func (s *Sound) Play() { s.PlayVolume(1) }

// PlayVolume is Play at a fixed linear volume in [0,1], scaled by the clip's Bus
// and Master.
func (s *Sound) PlayVolume(volume float64) {
	p := audioContext().NewPlayerFromBytes(s.pcm)
	p.SetVolume(clamp01(volume * busGain(s.Bus)))
	p.Play()
}

// AudioPlayer is a non-positional sound node, the analog of Godot's
// AudioStreamPlayer. It autoplays on Ready (if Autoplay), can Loop, and tracks
// completion by polling -- IsPlaying/IsFinished, the same poll-not-callback
// style as Timer (Godot exposes the end as a `finished` signal instead).
//
// Play restarts from the beginning; Pause/Resume halt and continue from the
// current position. Switching music ("game theme while playing, menu theme in
// the menu") is just two AudioPlayers: Pause one and Play/Resume the other --
// there is no "one sound per bus" rule, because a bus is a volume group, not a
// playback slot (put both on the "music" bus and one slider rides both).
//
// Mutate Volume any frame to fade; it is applied on the next Update.
type AudioPlayer struct {
	BaseNode

	Sound    *Sound
	Volume   float64 // linear [0,1]
	Bus      string  // mixer bus ("" = Master only)
	Loop     bool
	Autoplay bool

	player  *audio.Player
	started bool
	paused  bool
}

func NewAudioPlayer(s *Sound) *AudioPlayer {
	return InitNode(&AudioPlayer{Sound: s, Volume: 1})
}

func (a *AudioPlayer) Ready() {
	if a.Autoplay {
		a.Play()
	}
}

// Play (re)starts the clip from the beginning. A looping clip repeats until
// Stop; a one-shot ends on its own, after which IsFinished reports true.
func (a *AudioPlayer) Play() {
	if a.Sound == nil {
		return
	}

	a.Stop()

	if a.Loop {
		loop := audio.NewInfiniteLoop(bytes.NewReader(a.Sound.pcm), int64(len(a.Sound.pcm)))

		p, err := audioContext().NewPlayer(loop)
		if err != nil {
			return
		}

		a.player = p
	} else {
		a.player = audioContext().NewPlayerFromBytes(a.Sound.pcm)
	}

	a.player.SetVolume(a.gain())
	a.player.Play()
	a.started = true
	a.paused = false
}

// Stop halts playback and releases the player. IsFinished stays false until the
// clip is played again (Stop is not "reached the end").
func (a *AudioPlayer) Stop() {
	if a.player != nil {
		_ = a.player.Close()
		a.player = nil
	}

	a.started = false
	a.paused = false
}

// Pause halts playback but keeps the position, so Resume continues from the same
// spot -- unlike Stop, which releases the player so the next Play restarts from
// the beginning. The pair lets you duck one track for another (pause the game
// theme, play the menu theme) and pick it back up. No-op if nothing is playing.
func (a *AudioPlayer) Pause() {
	if a.player != nil && !a.paused {
		a.player.Pause()
		a.paused = true
	}
}

// Resume continues a Pause'd clip from where it stopped. No-op unless paused.
func (a *AudioPlayer) Resume() {
	if a.player != nil && a.paused {
		a.player.Play()
		a.paused = false
	}
}

// IsPaused reports whether playback is currently held by Pause.
func (a *AudioPlayer) IsPaused() bool { return a.paused }

func (a *AudioPlayer) IsPlaying() bool {
	return a.player != nil && a.player.IsPlaying()
}

// IsFinished reports a one-shot clip that has played and reached its end --
// sticky until the next Play, the poll analog of Godot's `finished` signal.
// A looping clip never finishes; a paused one isn't finished (it stopped on
// purpose, not by reaching the end).
func (a *AudioPlayer) IsFinished() bool {
	return a.started && !a.Loop && !a.paused && !a.IsPlaying()
}

func (a *AudioPlayer) Update(_ float64) {
	if a.player != nil {
		a.player.SetVolume(a.gain()) // re-applied each frame: live volume/bus/master
	}
}

// ExitTree stops playback when the node is freed (including when an ancestor is
// freed -- ExitTree cascades, see tree.go), so a removed AudioPlayer goes quiet.
func (a *AudioPlayer) ExitTree() { a.Stop() }

// gain is the node's own Volume scaled by its Bus and Master, clamped to [0,1].
func (a *AudioPlayer) gain() float64 { return clamp01(a.Volume * busGain(a.Bus)) }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}

	if v > 1 {
		return 1
	}

	return v
}
