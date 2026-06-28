package player

import "math/rand"

// usernamePool is the small set a name is drawn from at random when a player
// doesn't pick one. ponytail: random pick, names can collide -- uniqueness comes
// with real character creation later.
var usernamePool = []string{ //nolint:gochecknoglobals
	"Aldric", "Bryn", "Cael", "Dahlia", "Eira", "Fenn",
	"Goran", "Hild", "Ivo", "Juna", "Korin", "Lyra",
	"Mira", "Nox", "Orin", "Perra", "Quill", "Roon",
}

// RandomUsername returns a random name from the pool. Used as the fallback when a
// player confirms an empty name field.
func RandomUsername() string {
	return usernamePool[rand.Intn(len(usernamePool))]
}
