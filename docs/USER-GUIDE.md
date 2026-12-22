# LibreChair guide for organisers

A walkthrough of one conference from request to certificates. Menu names refer to the chair area
(**Manage conference** on the conference page).

## 1. Get a conference

1. Create an account and verify your email.
2. **Request a new conference** on the home page: name, acronym, dates, place, scope and organising
   committee. If it is part of a recurring series (for example an April and a May edition every
   year), give the series name.
3. A site administrator approves the request. You become the chair and receive an email with a link
   to the chair area. The conference starts as a **Draft**, visible only to the committee.

For later editions you do not need a new request: open the current edition, choose **Next edition**,
give the new name, acronym, URL name and dates. Settings, tracks, topics, the committee (optional)
and your email and document templates are copied; all deadlines move by the same number of days.

## 2. Set up

- **Settings**: call for papers text, contact email, deadlines (in the conference time zone), review
  mode (double-blind recommended), reviewers per paper, upload limit, whether authors see the reviews,
  reminder timing, AI assistance, who receives certificates.
- **Tracks & topics**: authors choose a track and tag topics; reviewers declare expertise in topics.
- **User directory**: browse registered users connected to this conference as chairs, reviewers, submitters or authors. Accounts with no recorded connection do not appear.
- **Committee**: invite PC members (one per line, `Name <email>`); they get an email with a link.
  Give reviewers expertise topics and an optional review limit.
- **Documents**: adjust the acceptance letter, certificate and committee certificate templates, upload a letterhead or frame
  image and a signature, and use **Preview PDF** to check them.
- **Emails → Templates**: optionally adapt the wording of any email the conference sends.

When ready, move the phase to **Open for submissions** (Overview). The conference appears on the
public list and authors can submit until the deadline.

## 3. Submissions

Authors submit title, abstract, keywords, topics, the author list and a PDF. They can edit and upload
new versions until the deadline, and withdraw. **Submissions** lists everything; open a paper to see
its details and download files.

## 4. Reviewing

1. Move the phase to **Reviewing** and, if you want bidding, turn on **Bidding open** in Settings.
   PC members mark papers as eager / willing / in a pinch / not willing in their reviewer area and
   declare conflicts.
2. **Assignments**: use **Automatic assignment → Preview**, check the proposal, then **Apply**.
   Adjust individual papers with **Add**. Co-authors and colleagues from the same institution are
   excluded automatically (you can remove an institution conflict on the paper's review page).
3. Reviewers receive an email, accept or decline, and write their review. With AI assistance on,
   they see an AI summary and draft review they can insert and edit.
4. **Reviews** shows progress, scores and controversial papers (large score spread). Send reminders
   from there; automatic reminders go out before and after the due date.
5. Reviewers who submitted their review can discuss the paper with you on its review page.

## 5. Decisions

1. **Decisions**: accept or reject each paper (sorted by weighted score), add a personal note for
   the authors if needed, or use **Accept all with weighted score ≥ X**.
2. Authors see nothing yet. When you are done, **Notify authors**: each paper's authors receive the
   decision email (with the reviews if allowed in Settings), and accepted papers automatically get
   their acceptance letter as a PDF attachment and link.
3. Move the phase to **Decisions** or **Camera-ready** so accepted authors can upload their final version.

## 6. After the conference

1. **Presented & certificates**: mark the papers that were presented.
2. **Issue certificates**: one certificate per presenting author (or per author, depending on
   Settings), emailed with a PDF and a verification link. Re-issuing replaces the previous one.
3. **Committee certificates**: on **Documents → Committee certificate**, issue a certificate to every
   committee member (or a selection). Chairs get *Program Committee Chair*, everyone else *Program
   Committee Member*; each member can be emailed the PDF. Re-issuing replaces the previous one.
4. **Conference statement**: on **Documents → Conference statement**, edit and preview one letter about the
   whole conference, save it and **Publish statement**. Share its link with participants and committee
   members who need it for their institution; it is not emailed. Publishing again revokes the previous one.
5. Anyone can check a certificate, letter or statement at the verification link or by scanning its QR code.
   **Documents → Issued documents** lets you resend or revoke a document.
6. Set the phase to **Finished** and, next season, create the **Next edition**.

## Bulk email

**Emails → Send email** writes to all authors, accepted authors, presenting authors, PC members or
reviewers with unfinished reviews. Use **Check recipients** first. Every email, including bulk ones,
appears in **Emails → Log** with its delivery status.

To announce your call for papers to people outside the system, choose **External mailing list
(announcement)** and paste the list, one person per line as `email,name` (rows copied from a
spreadsheet work too). The name fills `{{.Name}}`, e.g. "Prof. Dr. Ada Lovelace". **Check recipients**
shows how many will get it and which addresses were skipped (invalid, unsubscribed, or already sent
this conference's announcement). The emails then go out gradually under the server's daily limit;
the progress is shown on the same page. Every announcement carries an unsubscribe link: place it
yourself with `{{.UnsubscribeURL}}` (e.g. in your own language), otherwise a standard English footer
is added. Replies go to the conference's contact email.

## Site administration: all site users

Site administrators can open **Admin → All site users** to browse every registered account, including people who have not submitted a paper, and unverified or inactive accounts. Search by name, email, affiliation or country. This site-wide list is separate from each conference's user directory.
