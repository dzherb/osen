package main

import (
	"encoding/binary"
	"math"

	"osen/engine"
)

// --- Procedural audio -------------------------------------------------------

// tone builds a fading sine beep as a Sound -- the audio counterpart to the
// filled images this demo uses instead of shipping asset files. Samples are
// 16-bit LE stereo at engine.AudioSampleRate, the format NewSoundFromPCM wants.
func tone(freq, dur float64) *engine.Sound {
	n := int(dur * engine.AudioSampleRate)
	buf := make([]byte, 0, n*4)

	for i := range n {
		env := 1 - float64(i)/float64(n) // fade out, kills the click at the end
		s := int16(env * 6000 * math.Sin(2*math.Pi*freq*float64(i)/engine.AudioSampleRate))
		buf = binary.LittleEndian.AppendUint16(buf, uint16(s)) // left
		buf = binary.LittleEndian.AppendUint16(buf, uint16(s)) // right
	}

	return engine.NewSoundFromPCM(buf)
}

// pulseLoop builds a 1-second clip -- a short blip then silence -- so an
// AudioPlayer looping it gives a gentle background tick rather than a drone.
func pulseLoop() *engine.Sound {
	const (
		freq  = 330.0
		blipS = 0.06
	)

	total := engine.AudioSampleRate
	blip := int(blipS * engine.AudioSampleRate)
	buf := make([]byte, 0, total*4)

	for i := range total {
		var s int16

		if i < blip {
			env := 1 - float64(i)/float64(blip)
			s = int16(env * 4000 * math.Sin(2*math.Pi*freq*float64(i)/engine.AudioSampleRate))
		}

		buf = binary.LittleEndian.AppendUint16(buf, uint16(s))
		buf = binary.LittleEndian.AppendUint16(buf, uint16(s))
	}

	return engine.NewSoundFromPCM(buf)
}
