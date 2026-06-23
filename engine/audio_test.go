package engine

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testWAV builds a minimal mono 16-bit PCM WAV in memory so the decode path can
// be exercised with no asset file and no audio device.
func testWAV(samples []int16, sampleRate int) []byte {
	var buf bytes.Buffer

	w := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }

	sr := uint32(sampleRate)            //nolint:gosec // test fixture, fixed small value
	dataLen := uint32(len(samples)) * 2 //nolint:gosec // test fixture, fixed small value

	buf.WriteString("RIFF")
	w(uint32(36) + dataLen)
	buf.WriteString("WAVE")

	buf.WriteString("fmt ")
	w(uint32(16)) // PCM fmt chunk size
	w(uint16(1))  // PCM
	w(uint16(1))  // mono
	w(sr)         // sample rate
	w(sr * 2)     // byte rate (mono, 2 bytes/sample)
	w(uint16(2))  // block align
	w(uint16(16)) // bits per sample

	buf.WriteString("data")
	w(dataLen)

	for _, s := range samples {
		w(s)
	}

	return buf.Bytes()
}

func TestLoadSoundWAV(t *testing.T) {
	t.Parallel()

	samples := make([]int16, 400) // ~0.05s at 8000 Hz
	for i := range samples {
		samples[i] = int16(3000 * math.Sin(float64(i)*0.3))
	}

	fsys := fstest.MapFS{"beep.wav": &fstest.MapFile{Data: testWAV(samples, 8000)}}

	snd, err := LoadSound(fsys, "beep.wav")
	require.NoError(t, err)
	require.NotNil(t, snd)

	// Resampled 8000 mono -> 48000 stereo, so output dwarfs the input samples.
	assert.Greater(t, len(snd.pcm), len(samples)*2)
}

func TestLoadSoundUnsupportedFormat(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"x.flac": &fstest.MapFile{Data: []byte("nope")}}

	_, err := LoadSound(fsys, "x.flac")
	assert.Error(t, err)
}

func TestLoadSoundMissingFile(t *testing.T) {
	t.Parallel()

	_, err := LoadSound(fstest.MapFS{}, "missing.ogg")
	assert.Error(t, err)
}

// Pause/Resume before anything plays are safe no-ops and leave the poll state
// clean. Real pause-while-playing needs an audio device, so it's covered by the
// showcase run, not here (like the rest of AudioPlayer playback).
func TestAudioPlayerPauseResumeBeforePlay(t *testing.T) {
	t.Parallel()

	a := NewAudioPlayer(NewSoundFromPCM(nil))
	a.Pause()
	a.Resume()

	assert.False(t, a.IsPaused())
	assert.False(t, a.IsPlaying())
	assert.False(t, a.IsFinished())
}

// Not parallel: it mutates the global mixer.
//
//nolint:paralleltest // mutates the global audio mixer; must run alone
func TestAudioMixer(t *testing.T) {
	defer SetMasterVolume(1)
	defer SetBusVolume("music", 1)

	SetMasterVolume(0.5)
	assert.InDelta(t, 0.5, MasterVolume(), 1e-9)

	// Unknown bus reports 1, so its gain is just Master.
	assert.InDelta(t, 1.0, BusVolume("nope"), 1e-9)
	assert.InDelta(t, 0.5, busGain("nope"), 1e-9)

	// A set bus multiplies Master.
	SetBusVolume("music", 0.4)
	assert.InDelta(t, 0.4, BusVolume("music"), 1e-9)
	assert.InDelta(t, 0.2, busGain("music"), 1e-9) // 0.5 * 0.4

	// Both setters clamp to [0,1].
	SetMasterVolume(5)
	assert.InDelta(t, 1.0, MasterVolume(), 1e-9)
	SetMasterVolume(-1)
	assert.InDelta(t, 0.0, MasterVolume(), 1e-9)
}
