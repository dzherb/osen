package core

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadOrCreateAt(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "sub", "playerid") // sub dir must be created too

	id := loadOrCreateAt(path)
	require.Len(t, string(id), 32) // 16 bytes hex
	assert.Equal(t, id, loadOrCreateAt(path), "second call reads the saved id")

	other := loadOrCreateAt(filepath.Join(t.TempDir(), "playerid"))
	assert.NotEqual(t, id, other, "a different store mints a different id")
}

func TestLoadOrCreateAtNoStorage(t *testing.T) {
	t.Parallel()

	// Empty path = no disk: each call mints a fresh, unsaved id.
	first, second := loadOrCreateAt(""), loadOrCreateAt("")
	assert.NotEqual(t, first, second)
}

func TestPlayerIdentityEnvOverride(t *testing.T) {
	t.Setenv("OSEN_PLAYER_ID", "alice")
	assert.Equal(t, PlayerIdentity("alice"), LoadOrCreatePlayerIdentity())
}
