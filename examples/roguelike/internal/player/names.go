package player

import "math/rand"

// usernamePool is the small set a player's name is drawn from at random. ponytail:
// random pick, names can collide -- client-side name selection (and uniqueness)
// comes later.
var usernamePool = []string{ //nolint:gochecknoglobals
	"Aldric", "Bryn", "Cael", "Dahlia", "Eira", "Fenn",
	"Goran", "Hild", "Ivo", "Juna", "Korin", "Lyra",
	"Mira", "Nox", "Orin", "Perra", "Quill", "Roon",
}

// randomUsername returns a random name from the pool.
func randomUsername() string {
	return usernamePool[rand.Intn(len(usernamePool))]
}
