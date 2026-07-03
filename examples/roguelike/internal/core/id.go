package core

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// PlayerIdentity is a client's stable, self-issued identity. The client generates one
// on first launch and stores it on disk; on join it travels to the server, which
// maps it to a persistent Hero. ponytail: no auth -- whoever holds the id is the
// player. Fine for co-op among friends; add a server-issued secret if it ever
// goes public.
type PlayerIdentity string

// WorldIdentity is a world's stable, self-issued id, minted when the world is
// created and (once worlds persist) saved with it. Unlike the world's name or the
// server address it never changes -- so it's the right key for anything bound to a
// world across renames and an SP->host handoff, like the client's command history.
type WorldIdentity string

// NewWorldIdentity mints a fresh random world id.
func NewWorldIdentity() WorldIdentity { return WorldIdentity(randomID()) }

// LoadOrCreatePlayerIdentity returns this machine's player id, generating and saving a
// random one on first launch. On any filesystem error it falls back to a fresh
// in-memory id (identity just won't persist across restarts).
//
// OSEN_PLAYER_ID overrides everything: set it to run several distinct clients on
// one machine (otherwise they'd share the single stored id and map to one hero).
func LoadOrCreatePlayerIdentity() PlayerIdentity {
	if id := os.Getenv("OSEN_PLAYER_ID"); id != "" {
		return PlayerIdentity(id)
	}

	path, _ := playerIDPath()

	return loadOrCreateAt(path)
}

// loadOrCreateAt is the testable core of LoadOrCreatePlayerIdentity: read the id at
// path, or mint and persist a new one. An empty path means "no storage" -- the
// id is fresh and unsaved.
func loadOrCreateAt(path string) PlayerIdentity {
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if s := strings.TrimSpace(string(b)); s != "" {
				return PlayerIdentity(s)
			}
		}
	}

	id := PlayerIdentity(randomID())

	if path != "" {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, []byte(id), 0o600)
	}

	return id
}

func playerIDPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "osen-roguelike", "playerid"), nil
}

// randomID returns 128 bits of randomness as 32 hex chars. crypto/rand.Read never
// returns a short read in practice, so the error is ignored.
func randomID() string {
	var b [16]byte

	_, _ = rand.Read(b[:])

	return hex.EncodeToString(b[:])
}
