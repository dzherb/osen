package level

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"osen/examples/roguelike/internal/core"
	"osen/examples/roguelike/internal/player"
)

// fakeLog records To/ToOthers calls so a test can assert who each death line
// addressed without a real log or network.
type fakeLog struct {
	to, others int
}

func (l *fakeLog) Broadcast(string, core.LogKind)                {}
func (l *fakeLog) To(*player.Player, string, core.LogKind)       { l.to++ }
func (l *fakeLog) ToOthers(*player.Player, string, core.LogKind) { l.others++ }

func TestDeathWatcherAnnouncesOnceAndRearms(t *testing.T) {
	t.Parallel()

	p := player.New()
	log := &fakeLog{}
	w := NewDeathWatcher(p, log)

	w.Update(0) // alive: nothing
	assert.Zero(t, log.to)

	p.HP = 0 // die

	w.Update(0)
	w.Update(0) // still dead: must not re-announce
	assert.Equal(t, 1, log.to, "one personal line per death")
	assert.Equal(t, 1, log.others, "one global line per death")

	p.Revive()
	w.Update(0) // re-arm on revive

	p.HP = 0 // die again: a fresh run announces again

	w.Update(0)
	assert.Equal(t, 2, log.to)
	assert.Equal(t, 2, log.others)
}
