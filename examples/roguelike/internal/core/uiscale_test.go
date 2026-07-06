package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUIScale(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 1.0, UIScale(480), "baseline resolution scales 1:1")
	assert.Equal(t, 2.0, UIScale(960), "double the baseline height doubles UI scale")
	assert.Less(t, UIScale(240), 1.0, "below-baseline height shrinks UI scale")
}
