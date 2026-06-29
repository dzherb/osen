package core

// Reality is which of the world's two places is active: the City hub (where
// players gather and, later, spend their meta-progression) or a Forest run (a
// freshly generated dungeon). Lives in core so the level builders, the reality
// director, and -- when co-op lands -- the netcode wire can all name it.
type Reality int

const (
	Forest Reality = iota
	City
)
