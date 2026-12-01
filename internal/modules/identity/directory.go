package identity

import (
	"context"
	"strings"

	"github.com/librechair/librechair/internal/modules/identity/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
)

// ListDirectory is available only to site administrators, including for direct API calls.
func (s *Service) ListDirectory(ctx context.Context, search string, page int) ([]db.ListAdminUsersRow, bool, error) {
	if _, err := auth.RequireSiteAdmin(ctx); err != nil {
		return nil, false, err
	}
	search = strings.TrimSpace(search)
	if len([]rune(search)) > 200 || page < 1 || page > 100000 {
		return nil, false, httpx.BadRequest("Invalid search or page.")
	}
	if page < 1 || page > 100000 || len([]rune(search)) > 200 {
		return nil, false, httpx.BadRequest("Invalid search or page.")
	}
	rows, err := s.q.ListAdminUsers(ctx, db.ListAdminUsersParams{Search: search, PageOffset: int32((page - 1) * 50)})
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > 50
	if more {
		rows = rows[:50]
	}
	return rows, more, nil
}
