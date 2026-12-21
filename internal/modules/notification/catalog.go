package notification

import "fmt"

// placeholder is a data key a template may use. Sample is the value used for validation and previews.
type placeholder struct {
	Key, Desc string
	Sample    any
}

// templateInfo describes a conference-scoped email template for the editor. Placeholders list
// exactly the data keys the sending code passes (plus SiteName and SiteURL, added to every email).
type templateInfo struct {
	Key, Name, Description, Recipients string
	Placeholders                       []placeholder
}

const sampleSite = "https://librechair.example.org"

var (
	phConferenceName = placeholder{"ConferenceName", "Full conference name", "International Conference on Artificial Intelligence"}
	phAcronym        = placeholder{"Acronym", "Conference acronym", "ICAI 2027"}
	phNumber         = placeholder{"Number", "Paper number", 42}
	phTitle          = placeholder{"Title", "Paper title", "Learning to Rank Conference Papers with Graph Neural Networks"}
	phAuthorNames    = placeholder{"AuthorNames", "All authors, comma separated", "Ada Lovelace, Alan Turing"}
	phSubLink        = placeholder{"Link", "Link to the submission page", sampleSite + "/submissions/1b4e28ba-2fa1-11d2-883f-0016d3cca427"}
	phReviewLink     = placeholder{"Link", "Link to the review workspace", sampleSite + "/reviews/1b4e28ba-2fa1-11d2-883f-0016d3cca427"}
	phReviewerName   = placeholder{"ReviewerName", "Reviewer's full name (may be empty)", "Grace Hopper"}
	phDueDate        = placeholder{"DueDate", "Review due date in the conference time zone (empty when there is none)", "Friday, 12 March 2027, 23:59 (Europe/Istanbul)"}
	phNote           = placeholder{"Note", "The chairs' note to the authors (may be empty)", "Please address the reviewers' comments on the evaluation section."}
	phReviews        = placeholder{"Reviews", "The reviews as text (reviewer label, overall evaluation and comments); empty when authors may not see reviews", sampleReviews}
	phDocumentURL    = placeholder{"DocumentURL", "Public download link of the PDF", sampleSite + "/api/public/documents/0f8fad5b-d9cb-469f-a165-70867728950e/pdf"}
	phVerifyURL      = placeholder{"VerifyURL", "Verification page of the document", sampleSite + "/verify/0f8fad5b-d9cb-469f-a165-70867728950e"}

	commonPlaceholders = []placeholder{
		{"SiteName", "Name of this site", "LibreChair"},
		{"SiteURL", "Base URL of this site", sampleSite},
	}
)

const sampleReviews = `Reviewer 1
Overall evaluation: +2 (accept)

Comments to the authors:
A clear and well-motivated paper. The evaluation would benefit from one more baseline.

----------------------------------------

Reviewer 2
Overall evaluation: +1 (weak accept)

Comments to the authors:
Interesting idea; please clarify the complexity analysis in Section 4.`

// catalog lists every conference-scoped template in editor order.
var catalog = []templateInfo{
	{Key: "submission_received", Name: "Submission received", Description: "Sent when a paper is submitted.",
		Recipients: "Submitter and corresponding authors",
		Placeholders: []placeholder{phConferenceName, phAcronym, phNumber, phTitle, phAuthorNames,
			{"SubmitterName", "Full name of the person who submitted", "Ada Lovelace"}, phSubLink}},
	{Key: "submission_updated", Name: "Submission updated", Description: "Sent when an author changes the details, authors or paper of a submission.",
		Recipients: "Submitter and corresponding authors", Placeholders: []placeholder{phAcronym, phNumber, phTitle, phSubLink}},
	{Key: "submission_withdrawn", Name: "Submission withdrawn", Description: "Sent to the authors when a paper is withdrawn.",
		Recipients: "Submitter and corresponding authors", Placeholders: []placeholder{phAcronym, phNumber, phTitle, phSubLink}},
	{Key: "submission_withdrawn_chair", Name: "Submission withdrawn (chairs)", Description: "Tells the chairs that the authors withdrew a paper.",
		Recipients: "Conference chairs", Placeholders: []placeholder{phAcronym, phNumber, phTitle, phSubLink}},
	{Key: "camera_ready_received", Name: "Camera-ready received", Description: "Confirms an upload of the camera-ready version.",
		Recipients:   "Submitter and corresponding authors",
		Placeholders: []placeholder{phAcronym, phNumber, phTitle, {"Version", "Camera-ready version number", 2}, phSubLink}},
	{Key: "committee_invitation", Name: "Committee invitation", Description: "Invites someone to the program committee or as a chair.",
		Recipients: "The invited person",
		Placeholders: []placeholder{{"Name", "Invitee's name (may be empty)", "Grace Hopper"}, phConferenceName, phAcronym,
			{"RoleText", `"Program Committee member" or "Chair"`, "Program Committee member"},
			{"InviterName", "Name of the chair who sent the invitation", "Ada Lovelace"},
			{"Message", "Personal message from the inviter (may be empty)", "We would be delighted to have you on the committee."},
			{"Link", "Link to accept or decline the invitation", sampleSite + "/invitations/TOKEN"}}},
	{Key: "invitation_answered", Name: "Invitation answered", Description: "Tells the chairs that an invitation was accepted or declined.",
		Recipients: "Conference chairs",
		Placeholders: []placeholder{phAcronym, {"InviteeName", "Invitee's name (or email)", "Grace Hopper"},
			{"Email", "Invitee's email address", "grace@example.org"},
			{"Accepted", "true when accepted, false when declined (use {{if .Accepted}}...{{else}}...{{end}})", true},
			{"Link", "Link to the committee page", sampleSite + "/conferences/icai-2027/manage/committee"}}},
	{Key: "review_assigned", Name: "Review assigned", Description: "Sent to a reviewer when a paper is assigned.",
		Recipients:   "The reviewer",
		Placeholders: []placeholder{phReviewerName, phConferenceName, phAcronym, phNumber, phTitle, phDueDate, phReviewLink}},
	{Key: "review_declined_chair", Name: "Review declined (chairs)", Description: "Tells the chairs that a reviewer declined an assignment.",
		Recipients: "Conference chairs",
		Placeholders: []placeholder{phReviewerName, {"Reason", "Reason given by the reviewer (may be empty)", "Conflict of interest with an author."},
			phAcronym, phNumber, phTitle, {"Link", "Link to the paper's review overview", sampleSite + "/conferences/icai-2027/manage/reviews/ID"}}},
	{Key: "review_reminder", Name: "Review reminder", Description: "Reminds a reviewer of a review that is due soon or overdue (automatic or sent by a chair).",
		Recipients: "The reviewer",
		Placeholders: []placeholder{phReviewerName, phConferenceName, phAcronym, phNumber, phTitle, phDueDate,
			{"Overdue", "true when the due date has passed", false}, phReviewLink}},
	{Key: "decision_accepted", Name: "Decision: accepted", Description: "Sent when the chairs notify the authors that their paper was accepted.",
		Recipients: "Submitter and corresponding authors",
		Placeholders: []placeholder{phConferenceName, phAcronym, phNumber, phTitle, phAuthorNames, phNote, phReviews,
			{"CameraReadyDeadline", "Camera-ready deadline in the conference time zone (empty when not set)", "Monday, 3 May 2027, 23:59 (Europe/Istanbul)"},
			phSubLink}},
	{Key: "decision_rejected", Name: "Decision: rejected", Description: "Sent when the chairs notify the authors that their paper was not accepted.",
		Recipients:   "Submitter and corresponding authors",
		Placeholders: []placeholder{phConferenceName, phAcronym, phNumber, phTitle, phAuthorNames, phNote, phReviews, phSubLink}},
	{Key: "acceptance_letter", Name: "Acceptance letter", Description: "Delivers the acceptance letter (PDF attached).",
		Recipients:   "Submitter and corresponding authors",
		Placeholders: []placeholder{phConferenceName, phAcronym, phNumber, phTitle, phAuthorNames, phDocumentURL, phVerifyURL, phSubLink}},
	{Key: "certificate", Name: "Certificate", Description: "Delivers a participation certificate (PDF attached).",
		Recipients: "The certificate's recipient",
		Placeholders: []placeholder{{"Name", "Recipient's full name", "Ada Lovelace"}, phConferenceName, phAcronym, phNumber, phTitle,
			phDocumentURL, phVerifyURL}},
	{Key: "committee_certificate", Name: "Committee certificate", Description: "Delivers a program committee certificate (PDF attached).",
		Recipients: "The committee member",
		Placeholders: []placeholder{{"Name", "Member's full name", "Grace Hopper"},
			{"Role", "The member's role on the certificate", "Program Committee Member"}, phConferenceName, phAcronym, phDocumentURL, phVerifyURL}},
}

func templateByKey(key string) (templateInfo, bool) {
	for _, t := range catalog {
		if t.Key == key {
			return t, true
		}
	}
	return templateInfo{}, false
}

// allPlaceholders includes the keys added to every email.
func (t templateInfo) allPlaceholders() []placeholder {
	return append(append([]placeholder{}, t.Placeholders...), commonPlaceholders...)
}

func (t templateInfo) sampleData() map[string]any {
	data := map[string]any{}
	for _, p := range t.allPlaceholders() {
		data[p.Key] = p.Sample
	}
	return data
}

// defaultSource returns the built-in subject and body as editable template text.
func defaultSource(key string) (subject, body string, err error) {
	t := systemTemplates[key+".tmpl"]
	if t == nil {
		return "", "", fmt.Errorf("unknown template %q", key)
	}
	src := func(name string) (string, error) {
		d := t.Lookup(name)
		if d == nil || d.Tree == nil {
			return "", fmt.Errorf("template %q has no %q", key, name)
		}
		return d.Tree.Root.String(), nil
	}
	if subject, err = src("subject"); err != nil {
		return "", "", err
	}
	if body, err = src("body"); err != nil {
		return "", "", err
	}
	return subject, body, nil
}

// --- bulk email ---

var bulkPlaceholders = []placeholder{
	{"Name", "Recipient's full name", "Ada Lovelace"},
	phConferenceName, phAcronym,
	{"ConferenceURL", "Public conference page", sampleSite + "/conferences/icai-2027"},
}

func bulkSample() map[string]any {
	data := map[string]any{}
	for _, p := range bulkPlaceholders {
		data[p.Key] = p.Sample
	}
	return data
}

// overallLabels names the overall evaluation scale (-3..3).
var overallLabels = map[int]string{-3: "strong reject", -2: "reject", -1: "weak reject", 0: "borderline", 1: "weak accept", 2: "accept", 3: "strong accept"}

func scoreText(v int) string {
	n := fmt.Sprint(v)
	if v > 0 {
		n = "+" + n
	}
	if l, ok := overallLabels[v]; ok {
		return n + " (" + l + ")"
	}
	return n
}
