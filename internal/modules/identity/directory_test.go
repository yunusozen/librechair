package identity_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/platform/auth"
)

func TestUserDirectoryAuthorizationAndPagination(t *testing.T) {
	svc, _ := setup(t)
	ctx := context.Background()
	if _, _, err := svc.ListDirectory(ctx, "", 1); code(err) != "unauthorized" {
		t.Fatalf("anonymous access: %v", err)
	}
	if _, _, err := svc.ListDirectory(auth.WithUser(ctx, &auth.User{}), "", 1); code(err) != "forbidden" {
		t.Fatalf("non-admin access: %v", err)
	}
	admin := auth.WithUser(ctx, &auth.User{IsSiteAdmin: true})
	for i := 0; i < 51; i++ {
		err := svc.Signup(ctx, identity.SignupInput{Email: fmt.Sprintf("directory%02d@example.org", i), Password: "correct-horse-1", FirstName: "Test", LastName: "User", Affiliation: "University"})
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, more, err := svc.ListDirectory(admin, "directory", 1)
	if err != nil || len(rows) != 50 || !more {
		t.Fatalf("first page: %d %v %v", len(rows), more, err)
	}
	rows, more, err = svc.ListDirectory(admin, "directory", 2)
	if err != nil || len(rows) != 1 || more {
		t.Fatalf("second page: %d %v %v", len(rows), more, err)
	}
	rows, _, err = svc.ListDirectory(admin, "DIRECTORY03@", 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("search: %d %v", len(rows), err)
	}
	if _, _, err = svc.ListDirectory(admin, "", 0); code(err) != "bad_request" {
		t.Fatalf("invalid page: %v", err)
	}
}
