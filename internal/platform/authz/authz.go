// Package authz defines conference-scoped roles. The conference module implements Resolver;
// other modules receive it during wiring and must check roles in their service layer.
package authz

import (
	"context"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
)

// Roles of one user in one conference. Site admins get IsChair=true everywhere.
type Roles struct {
	ConferenceID uuid.UUID
	IsChair      bool
	IsPC         bool // true for chairs as well: chairs may review
}

// Resolver looks up a conference by slug together with the caller's roles.
// Returns httpx.ErrNotFound for unknown slugs and for drafts the caller may not see.
type Resolver interface {
	Resolve(ctx context.Context, slug string) (Roles, error)
}

// RequireChair resolves the conference and fails with 401/403 unless the caller is a chair.
func RequireChair(ctx context.Context, r Resolver, slug string) (*auth.User, Roles, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, Roles{}, err
	}
	roles, err := r.Resolve(ctx, slug)
	if err != nil {
		return nil, Roles{}, err
	}
	if !roles.IsChair {
		return nil, Roles{}, httpx.ErrForbidden
	}
	return u, roles, nil
}

// RequirePC resolves the conference and fails unless the caller is a PC member or chair.
func RequirePC(ctx context.Context, r Resolver, slug string) (*auth.User, Roles, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, Roles{}, err
	}
	roles, err := r.Resolve(ctx, slug)
	if err != nil {
		return nil, Roles{}, err
	}
	if !roles.IsPC {
		return nil, Roles{}, httpx.ErrForbidden
	}
	return u, roles, nil
}
