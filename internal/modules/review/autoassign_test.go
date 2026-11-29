package review

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/review/db"
)

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func reviewAssignmentFixture(dueSoonSent bool, last string, overdue int16) db.ReviewAssignment {
	a := db.ReviewAssignment{OverdueReminders: overdue}
	if last != "" {
		t := mustTime(last)
		a.LastReminderAt = &t
	}
	if dueSoonSent {
		t := mustTime("2027-03-07T12:00:00Z")
		a.DueSoonSentAt = &t
	}
	return a
}

func id(n byte) uuid.UUID { return uuid.UUID{n} }

func TestAutoAssignAlgorithm(t *testing.T) {
	ml, db_, hci := id(100), id(101), id(102)
	one := 1
	papers := []aaPaper{
		{ID: id(1), Number: 1, TopicIDs: []uuid.UUID{ml}, Need: 2, Assigned: map[uuid.UUID]bool{}},
		{ID: id(2), Number: 2, TopicIDs: []uuid.UUID{db_}, Need: 2, Assigned: map[uuid.UUID]bool{}},
		{ID: id(3), Number: 3, TopicIDs: []uuid.UUID{hci}, Need: 1, Assigned: map[uuid.UUID]bool{id(13): true}}, // existing (declined) assignment of Cid
		{ID: id(4), Number: 4, Need: 0, Assigned: map[uuid.UUID]bool{}},
	}
	reviewers := []aaReviewer{
		{ID: id(11), Name: "Ana", TopicIDs: []uuid.UUID{ml}},
		{ID: id(12), Name: "Bo", TopicIDs: []uuid.UUID{db_}},
		{ID: id(13), Name: "Cid", TopicIDs: []uuid.UUID{hci}, Max: &one},
		{ID: id(14), Name: "Dee", Load: 3},
	}
	in := aaInput{Papers: papers, Reviewers: reviewers,
		Bids: map[aaPair]string{
			{id(1), id(12)}: "no",    // Bo never reviews paper 1
			{id(2), id(11)}: "eager", // Ana wants paper 2
			{id(3), id(14)}: "pinch",
		},
		Conflicts: map[aaPair]bool{{id(1), id(13)}: true}, // Cid conflicted with paper 1
	}
	props, unfilled := autoAssign(in)
	got := map[uuid.UUID][]string{}
	for _, p := range props {
		got[in.Papers[p.Paper].ID] = append(got[in.Papers[p.Paper].ID], in.Reviewers[p.Reviewer].Name)
	}
	// paper 1: candidates Ana, Dee (Bo said no, Cid conflicted) -> both
	if g := got[id(1)]; len(g) != 2 || g[0] != "Ana" || g[1] != "Dee" {
		t.Fatalf("paper 1: %v", g)
	}
	// order: paper 1 (2 candidates), paper 3 (3), paper 2 (4)
	// paper 3: Bo (no bid, load 0) beats Ana (load 1) and Dee (pinch, load 4); Cid already had an assignment
	if g := got[id(3)]; len(g) != 1 || g[0] != "Bo" {
		t.Fatalf("paper 3: %v", g)
	}
	// paper 2: Ana's eager bid (3 - 1) beats Bo's topic match (0.5 + 1 - 0.5) beats Cid (0.5)
	if g := got[id(2)]; len(g) != 2 || g[0] != "Ana" || g[1] != "Bo" {
		t.Fatalf("paper 2: %v", g)
	}
	if len(got[id(4)]) != 0 {
		t.Fatalf("paper 4 needs nobody: %v", got[id(4)])
	}
	if len(unfilled) != 0 {
		t.Fatalf("unfilled: %+v", unfilled)
	}
	// deterministic
	again, _ := autoAssign(in)
	if len(again) != len(props) {
		t.Fatal("not deterministic")
	}
	for i := range again {
		if again[i] != props[i] {
			t.Fatalf("not deterministic at %d", i)
		}
	}
	// reasons
	for _, p := range props {
		if in.Papers[p.Paper].ID == id(1) && in.Reviewers[p.Reviewer].Name == "Ana" && p.Reason != "no bid, 1 matching topic" {
			t.Fatalf("reason %q", p.Reason)
		}
	}
}

func TestAutoAssignBalancesAndReportsUnfilled(t *testing.T) {
	var papers []aaPaper
	for i := 1; i <= 6; i++ {
		papers = append(papers, aaPaper{ID: id(byte(i)), Number: i, Need: 1, Assigned: map[uuid.UUID]bool{}})
	}
	two := 2
	reviewers := []aaReviewer{{ID: id(11), Name: "Ana", Max: &two}, {ID: id(12), Name: "Bo", Max: &two}}
	props, unfilled := autoAssign(aaInput{Papers: papers, Reviewers: reviewers, Bids: map[aaPair]string{}, Conflicts: map[aaPair]bool{}})
	load := map[string]int{}
	for _, p := range props {
		load[reviewers[p.Reviewer].Name]++
	}
	if load["Ana"] != 2 || load["Bo"] != 2 {
		t.Fatalf("load: %v", load)
	}
	missing := 0
	for _, u := range unfilled {
		missing += u.Missing
	}
	if len(unfilled) != 2 || missing != 2 {
		t.Fatalf("unfilled: %+v", unfilled)
	}

	// without limits the load is balanced: 6 papers, 2 reviewers -> 3 each
	reviewers = []aaReviewer{{ID: id(11), Name: "Ana"}, {ID: id(12), Name: "Bo"}}
	props, unfilled = autoAssign(aaInput{Papers: papers, Reviewers: reviewers, Bids: map[aaPair]string{}, Conflicts: map[aaPair]bool{}})
	load = map[string]int{}
	for _, p := range props {
		load[reviewers[p.Reviewer].Name]++
	}
	if load["Ana"] != 3 || load["Bo"] != 3 || len(unfilled) != 0 {
		t.Fatalf("balanced load: %v %v", load, unfilled)
	}
}

func TestReminderKind(t *testing.T) {
	due := mustTime("2027-03-10T12:00:00Z")
	cases := []struct {
		name            string
		now             string
		dueSoonSent     bool
		last            string
		overdueSent     int16
		days            int
		wantSoon, wantO bool
	}{
		{"too early", "2027-03-06T12:00:00Z", false, "", 0, 3, false, false},
		{"due soon", "2027-03-07T12:00:00Z", false, "", 0, 3, true, false},
		{"due soon once", "2027-03-08T12:00:00Z", true, "2027-03-07T12:00:00Z", 0, 3, false, false},
		{"disabled", "2027-03-09T12:00:00Z", false, "", 0, 0, false, false},
		{"overdue", "2027-03-10T13:00:00Z", true, "2027-03-07T12:00:00Z", 0, 3, false, true},
		{"first overdue right after due soon", "2027-03-10T13:00:00Z", true, "2027-03-09T12:00:00Z", 0, 3, false, true},
		{"overdue cadence", "2027-03-12T13:00:00Z", true, "2027-03-10T13:00:00Z", 1, 3, false, false},
		{"overdue again", "2027-03-13T13:00:00Z", true, "2027-03-10T13:00:00Z", 1, 3, false, true},
		{"overdue max", "2027-04-13T13:00:00Z", true, "2027-03-16T13:00:00Z", 3, 3, false, false},
	}
	for _, c := range cases {
		a := reviewAssignmentFixture(c.dueSoonSent, c.last, c.overdueSent)
		soon, over := reminderKind(a, due, c.days, mustTime(c.now))
		if soon != c.wantSoon || over != c.wantO {
			t.Fatalf("%s: got %v %v", c.name, soon, over)
		}
	}
}

func TestNeutralName(t *testing.T) {
	if n := neutralName("ICAE 2027-APR", "paper", "application/pdf", 12); n != "ICAE2027APR_paper_12.pdf" {
		t.Fatal(n)
	}
	if n := neutralName("Ü!", "supplementary", "application/zip", 3); n != "paper_supplementary_3.zip" {
		t.Fatal(n)
	}
}
