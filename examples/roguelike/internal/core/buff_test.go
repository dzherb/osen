package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuffsApplyTicksAndExpires(t *testing.T) {
	t.Parallel()

	var bs Buffs

	ticks := 0
	applied := false
	expired := false

	bs.Apply(Buff{
		Kind:     BuffFrozen,
		Duration: 1,
		Tick:     func(float64) { ticks++ },
		OnApply:  func() { applied = true },
		OnExpire: func() { expired = true },
	})

	assert.True(t, applied)
	assert.True(t, bs.Has(BuffFrozen))

	bs.Tick(0.5)
	assert.Equal(t, 1, ticks)
	assert.False(t, expired, "half the duration: still active")

	bs.Tick(0.6)
	assert.Equal(t, 2, ticks)
	assert.True(t, expired)
	assert.False(t, bs.Has(BuffFrozen))
}

func TestBuffsApplySameKindWithoutMergeRestarts(t *testing.T) {
	t.Parallel()

	var bs Buffs

	applies, expires := 0, 0

	newBuff := func(dur float64) Buff {
		return Buff{
			Kind:     BuffLevitate,
			Duration: dur,
			OnApply:  func() { applies++ },
			OnExpire: func() { expires++ },
		}
	}

	bs.Apply(newBuff(5))
	assert.Equal(t, 1, applies)

	// Same Kind, no Merge rule: the old instance is cleanly expired and the new
	// one applied fresh, not stacked.
	bs.Apply(newBuff(2))
	assert.Equal(t, 1, expires, "re-application must expire the old instance")
	assert.Equal(t, 2, applies)
	assert.Len(t, bs.active, 1, "still exactly one instance of the Kind")
}

func TestBuffsApplySameKindMergesViaKeepStrongest(t *testing.T) {
	t.Parallel()

	var bs Buffs

	weak := Buff{Kind: BuffBurning, Magnitude: 1, Duration: 10, Merge: KeepStrongest}
	strong := Buff{Kind: BuffBurning, Magnitude: 5, Duration: 2, Merge: KeepStrongest}

	bs.Apply(weak)
	bs.Apply(strong)

	assert.Len(t, bs.active, 1, "buffs of the same Kind never stack")
	assert.InDelta(t, 5, bs.active[0].Magnitude, 1e-9, "the stronger tick survives")
	assert.InDelta(
		t,
		10,
		bs.active[0].Duration,
		1e-9,
		"the longer duration survives even though it came from the weaker buff",
	)
}

func TestBuffsRemove(t *testing.T) {
	t.Parallel()

	var bs Buffs

	expired := false

	bs.Apply(Buff{Kind: BuffFrozen, Duration: 100, OnExpire: func() { expired = true }})

	bs.Remove(BuffFrozen)

	assert.True(t, expired)
	assert.False(t, bs.Has(BuffFrozen))

	bs.Remove(BuffFrozen) // no-op, must not panic
}

func TestBuffsClear(t *testing.T) {
	t.Parallel()

	var bs Buffs

	expired := 0

	bs.Apply(Buff{Kind: BuffFrozen, Duration: 100, OnExpire: func() { expired++ }})
	bs.Apply(Buff{Kind: BuffLevitate, Permanent: true, OnExpire: func() { expired++ }})

	bs.Clear()

	assert.Equal(t, 2, expired)
	assert.False(t, bs.Has(BuffFrozen))
	assert.False(t, bs.Has(BuffLevitate))
}

// TestBuffsApplyDuringTickIsNotLost drives the "every N seconds, grant a random
// buff from a pool" pattern: a buff's own Tick reapplies (Applies) a second buff
// on the same Buffs it's actively ticking through. Before the ticking guard this
// was silently dropped -- Tick's in-place filter (`alive := bs.active[:0]`)
// aliases the same backing array Apply's append would write into, and Tick's
// final `bs.active = alive` clobbered that append.
func TestBuffsApplyDuringTickIsNotLost(t *testing.T) {
	t.Parallel()

	var bs Buffs

	granted := false

	bs.Apply(Buff{
		Kind:     BuffFrozen,
		Duration: 10,
		Tick: func(float64) {
			if !granted {
				granted = true

				bs.Apply(Buff{Kind: BuffLevitate, Duration: 5})
			}
		},
	})

	bs.Tick(0.1)

	assert.True(t, bs.Has(BuffFrozen))
	assert.True(
		t,
		bs.Has(BuffLevitate),
		"a buff applied from within another buff's Tick must survive",
	)
	assert.Len(t, bs.active, 2)
}

// TestBuffsApplyDuringTickSurvivesAlongsideExpiry checks the reentrant Apply
// still lands even when the same Tick call is also filtering out an unrelated
// expired buff -- the two code paths (append vs. drop) share the aliased array,
// so both must come out right together.
func TestBuffsApplyDuringTickSurvivesAlongsideExpiry(t *testing.T) {
	t.Parallel()

	var bs Buffs

	bs.Apply(Buff{Kind: BuffBurning, Duration: 0.05}) // expires this tick
	bs.Apply(Buff{
		Kind:     BuffFrozen,
		Duration: 10,
		Tick:     func(float64) { bs.Apply(Buff{Kind: BuffLevitate, Duration: 5}) },
	})

	bs.Tick(0.1)

	assert.False(t, bs.Has(BuffBurning), "the expired buff still drops")
	assert.True(t, bs.Has(BuffFrozen))
	assert.True(t, bs.Has(BuffLevitate), "the reentrant Apply still lands")
}

// TestBuffsRemoveDuringTickIsDeferredSafely covers "on expire, chain into
// removing another buff" -- OnExpire calling Remove on the same Buffs mid-Tick.
func TestBuffsRemoveDuringTickIsDeferredSafely(t *testing.T) {
	t.Parallel()

	var bs Buffs

	bs.Apply(Buff{Kind: BuffRegen, Duration: 10})
	bs.Apply(Buff{
		Kind:     BuffBurning,
		Duration: 0.05, // expires this tick
		OnExpire: func() { bs.Remove(BuffRegen) },
	})

	bs.Tick(0.1)

	assert.False(t, bs.Has(BuffBurning))
	assert.False(t, bs.Has(BuffRegen), "Remove called from OnExpire must still take effect")
}

// TestBuffsClearDuringTickIsDeferredSafely covers a buff whose own Tick clears
// the whole Buffs (e.g. a "purge" effect) -- Clear must still run every
// survivor's OnExpire once Tick's own pass is done.
func TestBuffsClearDuringTickIsDeferredSafely(t *testing.T) {
	t.Parallel()

	var bs Buffs

	cleared := 0

	bs.Apply(Buff{Kind: BuffRegen, Duration: 10, OnExpire: func() { cleared++ }})
	bs.Apply(Buff{
		Kind:     BuffFrozen,
		Duration: 10,
		OnExpire: func() { cleared++ },
		Tick:     func(float64) { bs.Clear() },
	})

	bs.Tick(0.1)

	assert.Equal(t, 2, cleared)
	assert.Empty(t, bs.active)
}

func TestNewBurningDamagesOverTime(t *testing.T) {
	t.Parallel()

	hp := NewHealth(100)

	var bs Buffs
	bs.Apply(NewBurning(&hp, 10, 1)) // 10 dps for 1s = 10 hp total

	for range 60 { // 1 second at 1/60 dt
		bs.Tick(1.0 / 60.0)
	}

	// 60 ticks of 1/60s don't sum to exactly 1.0 in float64, so the last partial
	// tick can round to one extra whole point of carried damage -- assert the
	// total lands within 1 hp of the expected 10, not on the exact number.
	assert.InDelta(t, 90, hp.HP, 1)
	assert.False(t, bs.Has(BuffBurning), "expired after its duration")
}

func TestNewRegenHealsOverTime(t *testing.T) {
	t.Parallel()

	hp := NewHealth(100)
	hp.HP = 50

	var bs Buffs
	bs.Apply(NewRegen(&hp, 5, 2, false)) // 5 hp/s for 2s = 10 hp total

	for range 120 {
		bs.Tick(1.0 / 60.0)
	}

	assert.InDelta(t, 60, hp.HP, 1)
}

func TestNewStatModScalesAndRestores(t *testing.T) {
	t.Parallel()

	speed := 100.0

	var bs Buffs
	bs.Apply(NewStatMod(BuffSpeed, &speed, 2, 1))

	assert.InDelta(t, 200, speed, 1e-9)

	bs.Tick(1.1) // past the duration

	assert.InDelta(t, 100, speed, 1e-9, "restored to the pre-buff value")
}
