package review

import (
	"sort"
	"strings"

	"github.com/google/uuid"
)

// Automatic assignment: a deterministic greedy algorithm, kept free of I/O so it can be unit tested.

type aaPaper struct {
	ID       uuid.UUID
	Number   int
	Title    string
	TopicIDs []uuid.UUID
	Need     int                // reviewers still missing
	Assigned map[uuid.UUID]bool // reviewers with any existing assignment (also declined: they cannot be re-added)
}

type aaReviewer struct {
	ID       uuid.UUID
	Name     string
	TopicIDs []uuid.UUID
	Max      *int // nil = no limit
	Load     int  // current non-declined assignments
}

type aaPair struct{ Sub, User uuid.UUID }

type aaInput struct {
	Papers    []aaPaper
	Reviewers []aaReviewer
	Bids      map[aaPair]string
	Conflicts map[aaPair]bool // author and stored conflicts
}

type aaProposal struct {
	Paper    int // index into Papers
	Reviewer int // index into Reviewers
	Reason   string
}

type aaUnfilled struct {
	Paper   int
	Missing int
}

const loadPenalty = 0.5

var bidScore = map[string]float64{"eager": 3, "willing": 2, "pinch": 1, "": 0.5}

func matchingTopics(a, b []uuid.UUID) int {
	n := 0
	for _, x := range a {
		for _, y := range b {
			if x == y {
				n++
			}
		}
	}
	return n
}

// autoAssign fills papers greedily: papers with the fewest eligible reviewers first; for each open
// slot the reviewer with the best score (bid + matching topics - load penalty) is chosen, ties broken
// by lower load, then name, then id. Eligible: not conflicted, not already assigned, bid != "no",
// below their maximum number of reviews.
func autoAssign(in aaInput) ([]aaProposal, []aaUnfilled) {
	load := make([]int, len(in.Reviewers))
	for i, r := range in.Reviewers {
		load[i] = r.Load
	}
	taken := map[aaPair]bool{}
	eligible := func(p aaPaper, ri int) bool {
		r := in.Reviewers[ri]
		key := aaPair{p.ID, r.ID}
		switch {
		case p.Assigned[r.ID], taken[key], in.Conflicts[key], in.Bids[key] == "no":
			return false
		case r.Max != nil && load[ri] >= *r.Max:
			return false
		}
		return true
	}
	order := []int{}
	candidates := map[int]int{}
	for pi, p := range in.Papers {
		if p.Need <= 0 {
			continue
		}
		order = append(order, pi)
		for ri := range in.Reviewers {
			if eligible(p, ri) {
				candidates[pi]++
			}
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if candidates[a] != candidates[b] {
			return candidates[a] < candidates[b]
		}
		return in.Papers[a].Number < in.Papers[b].Number
	})

	var proposals []aaProposal
	var unfilled []aaUnfilled
	for _, pi := range order {
		p := in.Papers[pi]
		missing := p.Need
		for missing > 0 {
			best, bestScore := -1, 0.0
			for ri, r := range in.Reviewers {
				if !eligible(p, ri) {
					continue
				}
				score := bidScore[in.Bids[aaPair{p.ID, r.ID}]] + float64(matchingTopics(p.TopicIDs, r.TopicIDs)) - loadPenalty*float64(load[ri])
				if best < 0 || better(score, load[ri], r, bestScore, load[best], in.Reviewers[best]) {
					best, bestScore = ri, score
				}
			}
			if best < 0 {
				break
			}
			r := in.Reviewers[best]
			taken[aaPair{p.ID, r.ID}] = true
			load[best]++
			missing--
			proposals = append(proposals, aaProposal{Paper: pi, Reviewer: best, Reason: reasonFor(in.Bids[aaPair{p.ID, r.ID}], matchingTopics(p.TopicIDs, r.TopicIDs))})
		}
		if missing > 0 {
			unfilled = append(unfilled, aaUnfilled{Paper: pi, Missing: missing})
		}
	}
	sort.SliceStable(proposals, func(i, j int) bool {
		a, b := proposals[i], proposals[j]
		if in.Papers[a.Paper].Number != in.Papers[b.Paper].Number {
			return in.Papers[a.Paper].Number < in.Papers[b.Paper].Number
		}
		return in.Reviewers[a.Reviewer].Name < in.Reviewers[b.Reviewer].Name
	})
	sort.SliceStable(unfilled, func(i, j int) bool { return in.Papers[unfilled[i].Paper].Number < in.Papers[unfilled[j].Paper].Number })
	return proposals, unfilled
}

func better(score float64, load int, r aaReviewer, bestScore float64, bestLoad int, b aaReviewer) bool {
	const eps = 1e-9
	switch {
	case score > bestScore+eps:
		return true
	case score < bestScore-eps:
		return false
	case load != bestLoad:
		return load < bestLoad
	case r.Name != b.Name:
		return r.Name < b.Name
	}
	return r.ID.String() < b.ID.String()
}

func reasonFor(bid string, topics int) string {
	parts := []string{}
	if bid == "" {
		parts = append(parts, "no bid")
	} else {
		parts = append(parts, bid+" bid")
	}
	switch topics {
	case 0:
		parts = append(parts, "no matching topics")
	case 1:
		parts = append(parts, "1 matching topic")
	default:
		parts = append(parts, itoa(topics)+" matching topics")
	}
	return strings.Join(parts, ", ")
}
