package engine

// EaseFunc maps linear progress in [0,1] to eased progress. Most curves stay in
// [0,1]; overshoot eases (Back) deliberately exceed it mid-flight but still
// return 0 at 0 and 1 at 1, so a track always lands exactly on its target.
// Pass any func(float64) float64 for a custom curve.
type EaseFunc func(float64) float64

func EaseLinear(t float64) float64  { return t }
func EaseInQuad(t float64) float64  { return t * t }
func EaseOutQuad(t float64) float64 { return t * (2 - t) } //nolint:mnd // standard easing

func EaseInOutQuad(t float64) float64 {
	if t < 0.5 { //nolint:mnd // standard easing
		return 2 * t * t
	}

	return -1 + (4-2*t)*t //nolint:mnd // standard easing
}

func EaseOutCubic(t float64) float64 {
	u := t - 1

	return u*u*u + 1
}

// EaseOutBack overshoots past the target then settles -- the classic UI "pop".
func EaseOutBack(t float64) float64 {
	const c = 1.70158

	u := t - 1

	return 1 + (c+1)*u*u*u + c*u*u
}

// Tween animates values over time with easing, the way Godot's Tween node does.
// Build it with the fluent setters, add it to the tree, and it ticks itself
// each frame from Update. Tracks added back-to-back run in parallel; call Then()
// to make the next ones wait for the current ones to finish (sequencing for
// cutscenes).
//
//	tw := engine.NewTween()
//	tw.MoveTo(node, target, 0.5).Ease(engine.EaseOutQuad) // 0.5s move...
//	tw.FadeTo(sprite, 0, 0.5)                              // ...fading at once
//	tw.Then().ScaleTo(node, engine.Vector2{X: 2, Y: 2}, 0.3).Ease(engine.EaseOutBack)
//	node.AddChild(tw)
//
// Poll IsFinished() (sticky, like Timer), or set AutoFree to have it QueueFree
// itself when done -- the fire-and-forget path for one-shot effects. Set Loop to
// restart forever (IsFinished then never reports true).
//
// Each track reads its "from" value when it activates, not when built, so a
// delayed or looped track picks up wherever the value currently is.
type Tween struct {
	BaseNode

	Loop     bool
	AutoFree bool

	tracks   []*tweenTrack
	cursor   float64 // start offset applied to tracks added now; Then() advances it
	elapsed  float64
	finished bool
}

type tweenTrack struct {
	delay, dur float64
	ease       EaseFunc
	capture    func()          // read the "from" value when the track activates
	apply      func(p float64) // write the interpolated value; p is eased [0,1]
	started    bool
	done       bool
}

func NewTween() *Tween { return InitNode(&Tween{}) }

// Float tweens *p to `to` over dur seconds.
func (tw *Tween) Float(p *float64, to, dur float64) *Tween {
	var from float64

	return tw.add(dur,
		func() { from = *p },
		func(t float64) { *p = from + (to-from)*t },
	)
}

// Vec2 tweens *p to `to` over dur seconds.
func (tw *Tween) Vec2(p *Vector2, to Vector2, dur float64) *Tween {
	var from Vector2

	return tw.add(dur,
		func() { from = *p },
		func(t float64) { *p = from.Lerp(to, t) },
	)
}

// MoveTo / ScaleTo tween a node's local position / scale; FadeTo tweens a
// sprite's opacity. Thin wrappers over Vec2/Float on the right pointer -- the
// position, alpha, scale shorthands games reach for most.
func (tw *Tween) MoveTo(n Node, to Vector2, dur float64) *Tween {
	return tw.Vec2(&n.Transform().Position, to, dur)
}

func (tw *Tween) ScaleTo(n Node, to Vector2, dur float64) *Tween {
	return tw.Vec2(&n.Transform().Scale, to, dur)
}

func (tw *Tween) FadeTo(s *Sprite, to, dur float64) *Tween {
	return tw.Float(&s.Alpha, to, dur)
}

// Call fires fn once when the track activates -- a zero-duration step. Chained
// after Then() it runs when the preceding tracks finish, the on-finish hook a
// poll-only Tween otherwise lacks: fade a value out, then stop the thing.
//
//	tw.Float(&p.Volume, 0, 0.5).Then().Call(func() { p.Pause() })
//
// Under Loop it fires once per cycle.
func (tw *Tween) Call(fn func()) *Tween {
	return tw.add(0, func() {}, func(float64) { fn() })
}

// Ease sets the easing curve for the most recently added track (default linear).
func (tw *Tween) Ease(fn EaseFunc) *Tween {
	if n := len(tw.tracks); n > 0 {
		tw.tracks[n-1].ease = fn
	}

	return tw
}

// Then makes subsequently added tracks start only after every track added so
// far has finished -- turning parallel tracks into a sequence.
func (tw *Tween) Then() *Tween {
	tw.cursor = tw.total()

	return tw
}

func (tw *Tween) Update(dt float64) {
	if tw.finished || len(tw.tracks) == 0 {
		return
	}

	tw.elapsed += dt

	for _, tr := range tw.tracks {
		local := tw.elapsed - tr.delay
		if local < 0 {
			continue // not started yet
		}

		if !tr.started {
			tr.capture()
			tr.started = true
		}

		if local >= tr.dur {
			if !tr.done {
				tr.apply(1) // snap exactly onto the target
				tr.done = true
			}

			continue
		}

		tr.apply(tr.ease(local / tr.dur))
	}

	total := tw.total()
	if tw.elapsed < total {
		return
	}

	if tw.Loop {
		tw.elapsed -= total // carry the remainder so loops don't drift
		for _, tr := range tw.tracks {
			tr.started, tr.done = false, false
		}

		return
	}

	tw.finished = true
	if tw.AutoFree {
		tw.QueueFree()
	}
}

// IsFinished reports the tween reached the end of its last track. Sticky once
// true; always false while Loop is set.
func (tw *Tween) IsFinished() bool { return tw.finished }

func (tw *Tween) add(dur float64, capture func(), apply func(float64)) *Tween {
	tw.tracks = append(tw.tracks, &tweenTrack{
		delay:   tw.cursor,
		dur:     dur,
		ease:    EaseLinear,
		capture: capture,
		apply:   apply,
	})

	return tw
}

// total is the end time of the last-finishing track.
func (tw *Tween) total() float64 {
	var latest float64

	for _, tr := range tw.tracks {
		if end := tr.delay + tr.dur; end > latest {
			latest = end
		}
	}

	return latest
}
