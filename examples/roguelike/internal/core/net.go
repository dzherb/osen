package core

import "osen/engine"

// NetRole is an embeddable mixin carrying an entity's network authority -- the
// one-line replacement for the auth field + Authority() method that every
// networked entity (Player/Enemy/Projectile/Hitbox) used to copy. The zero value
// is AuthorityRemote (a drawn-only client copy), so the NewNet* constructors
// need no init; the authoritative New* constructors call SetServer.
//
// Embed it and the entity satisfies engine.Synchronizable's Authority() for
// free; branch its Update/Layer/Mask on IsServer/IsRemote.
type NetRole struct {
	auth engine.Authority
}

func (r *NetRole) Authority() engine.Authority { return r.auth }
func (r *NetRole) IsRemote() bool              { return r.auth == engine.AuthorityRemote }
func (r *NetRole) IsServer() bool              { return r.auth == engine.AuthorityServer }

// SetServer marks this entity authoritative (simulated, not interpolated).
func (r *NetRole) SetServer() { r.auth = engine.AuthorityServer }

// SetRemote marks this entity a drawn-only client copy (interpolated, not
// simulated). The client spawn path calls this on every node it builds from a
// snapshot, so net constructors no longer have to reset the role themselves.
func (r *NetRole) SetRemote() { r.auth = engine.AuthorityRemote }
