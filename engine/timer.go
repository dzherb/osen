package engine

// Timer is a non-drawing node that counts down so game code never hand-rolls an
// `elapsed float64`. Add it to the tree and poll IsFinished() from a parent's
// Update -- the same poll-not-callback style as CollisionState/HoverState.
//
//	OneShot true  -> fires once; IsFinished() then stays true until Reset().
//	OneShot false -> repeats; IsFinished() pulses true for the one frame it
//	                 wraps, carrying the remainder so the cadence doesn't drift.
//
// Spawn-in-2s: make NewTimer(2, true), then `if t.IsFinished() { spawn() }`.
// Cooldown: make NewTimer(0.5, true), then on press `if t.IsFinished() {
// attack(); t.Reset() }`.
type Timer struct {
	BaseNode

	Duration float64
	OneShot  bool

	elapsed  float64
	finished bool
	running  bool
}

func NewTimer(duration float64, oneShot bool) *Timer {
	return InitNode(&Timer{Duration: duration, OneShot: oneShot, running: true})
}

func (t *Timer) Update(dt float64) {
	if !t.running {
		return
	}

	if !t.OneShot {
		t.finished = false // clear last frame's pulse
	}

	if t.Duration <= 0 {
		return
	}

	t.elapsed += dt
	if t.elapsed < t.Duration {
		return
	}

	t.finished = true
	if t.OneShot {
		t.running = false
		t.elapsed = t.Duration
	} else {
		t.elapsed -= t.Duration
	}
}

// IsFinished reports that the timer reached its duration: sticky for a one-shot
// (until Reset), a one-frame pulse each cycle for a repeating timer.
func (t *Timer) IsFinished() bool { return t.finished }

// TimeLeft is seconds remaining until the next fire, clamped to >= 0.
func (t *Timer) TimeLeft() float64 {
	left := t.Duration - t.elapsed
	if left < 0 {
		return 0
	}

	return left
}

// Reset restarts the countdown from zero and resumes a stopped one-shot.
func (t *Timer) Reset() {
	t.elapsed = 0
	t.finished = false
	t.running = true
}
