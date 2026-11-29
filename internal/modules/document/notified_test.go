package document

import (
	"testing"

	"github.com/google/uuid"
)

// Letters and certificates follow the decision notified to the authors, not the recorded one.
func TestDocumentsRequireNotifiedAcceptance(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	sam := w.user("sam@example.org", "Sam", "Submitter")
	recorded := w.sub("accepted", true, sam.ID, author("Ada", "ada@example.org", true, true))
	w.subs[len(w.subs)-1].NotifiedStatus = "" // decision recorded, not notified
	withdrawn := w.sub("withdrawn", true, sam.ID, author("Bob", "bob@example.org", true, true))
	w.subs[len(w.subs)-1].NotifiedStatus = "accepted"

	for name, issue := range map[string]func() (DocIssueResult, error){
		"letters": func() (DocIssueResult, error) {
			return w.svc.IssueLetters(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{recorded.ID, withdrawn.ID}})
		},
		"certificates": func() (DocIssueResult, error) {
			return w.svc.IssueCertificates(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{recorded.ID, withdrawn.ID}})
		},
	} {
		res, err := issue()
		if err != nil || res.Issued != 0 || len(res.Skipped) != 2 {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		reasons := map[uuid.UUID]string{}
		for _, s := range res.Skipped {
			reasons[s.SubmissionId] = s.Reason
		}
		if reasons[recorded.ID] != "Acceptance not yet notified to the authors." || reasons[withdrawn.ID] != "The paper was withdrawn." {
			t.Fatalf("%s: reasons %v", name, reasons)
		}
	}
	// "issue all" silently leaves them out
	if res, err := w.svc.IssueLetters(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{}}); err != nil || res.Issued != 0 {
		t.Fatalf("all: %+v %v", res, err)
	}
}
