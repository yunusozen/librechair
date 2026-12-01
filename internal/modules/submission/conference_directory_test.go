package submission_test

import (
	"context"
	"testing"
)

func TestConferenceDirectoryScopeAndAuthorization(t *testing.T) {
	e := setup(t)
	first := e.newConf("first-conf")
	second := e.newConf("second-conf")
	authorCtx, _ := e.user("submitter@example.org", "Submitter", false)
	e.user("bob@example.org", "Bob", false)
	e.user("unrelated@example.org", "Unrelated", false)
	if _, err := e.svc.Create(authorCtx, first.slug, validInput(first), pdf("paper.pdf")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ConferenceDirectory(context.Background(), first.slug); code(err) != "unauthorized" {
		t.Fatalf("anonymous access: %v", err)
	}
	if _, err := e.svc.ConferenceDirectory(authorCtx, first.slug); code(err) != "forbidden" {
		t.Fatalf("author access: %v", err)
	}
	rows, err := e.svc.ConferenceDirectory(e.chairCtx, first.slug)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, row := range rows {
		found[row.Email] = true
	}
	if !found["chair@example.org"] || !found["submitter@example.org"] || !found["bob@example.org"] || found["unrelated@example.org"] {
		t.Fatalf("unexpected directory: %v", found)
	}
	rows, err = e.svc.ConferenceDirectory(e.chairCtx, second.slug)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Email == "submitter@example.org" || row.Email == "bob@example.org" {
			t.Fatalf("user from first conference leaked: %s", row.Email)
		}
	}
}
