package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type fsmOwner struct {
	enters int
	ticks  int
}

var (
	fsmA State[*fsmOwner] = fsmStateA{} //nolint:gochecknoglobals
	fsmB State[*fsmOwner] = fsmStateB{} //nolint:gochecknoglobals
)

// fsmStateA ticks twice, then hands off to B.
type fsmStateA struct{}

func (fsmStateA) Enter(o *fsmOwner) { o.enters++ }

func (fsmStateA) Update(o *fsmOwner, _ float64) State[*fsmOwner] {
	o.ticks++
	if o.ticks >= 2 {
		return fsmB
	}

	return fsmA
}

type fsmStateB struct{}

func (fsmStateB) Enter(o *fsmOwner)                          { o.enters++ }
func (fsmStateB) Update(*fsmOwner, float64) State[*fsmOwner] { return fsmB }

func TestMachineEnterAndTransition(t *testing.T) {
	t.Parallel()

	o := &fsmOwner{}

	var m Machine[*fsmOwner]

	m.Start(o, fsmA)
	assert.Equal(t, 1, o.enters, "Start runs Enter once")
	assert.Equal(t, fsmA, m.Current())

	m.Tick(o, 0) // stays in A: no new Enter
	assert.Equal(t, 1, o.ticks)
	assert.Equal(t, 1, o.enters)
	assert.Equal(t, fsmA, m.Current())

	m.Tick(o, 0) // A -> B: Enter runs once
	assert.Equal(t, fsmB, m.Current())
	assert.Equal(t, 2, o.enters)

	m.Tick(o, 0) // stays in B: no new Enter
	assert.Equal(t, 2, o.enters)
}
