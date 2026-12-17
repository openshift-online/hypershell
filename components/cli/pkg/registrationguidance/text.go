package registrationguidance

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Text is the guidance text of hsctl (CLI-RVER-01, "Guidance text"): the state
// line, the mode statement, the content of the guidance kind, the open pull
// request, the last check, and the verification request. It writes the file content and the
// entry as their exact lines between an empty line before and after, and each
// link on its own line. No line starts with "Error" or "Warning", so the
// guidance never reads as an error, also in the mode observe.
func Text(repo Repository, g Guidance) string {
	var t text
	t.line("Repository " + Plain(repo.Name) + " (" + Plain(repo.ID) + "): " + stateText(repo))
	t.modeStatement(repo)
	t.kindContent(repo, g)
	t.pullRequest(repo)
	t.lastCheck(repo)
	if repo.CanRequestVerification() {
		t.line("The registrant, an owner, or a platform admin can request a verification now:")
		t.line("  hsctl verify repository " + Plain(repo.ID))
		t.line("Without a request, verification can take up to one hour after the file is committed.")
	}
	return t.String()
}

func stateText(repo Repository) string {
	state := repo.VerificationState
	if state == "" {
		state = "unknown"
	}
	s := "verification state " + Plain(state)
	if repo.VerificationReason != "" {
		s += ", reason " + Plain(repo.VerificationReason)
	}
	return s
}

type text struct{ strings.Builder }

func (t *text) line(s string) {
	t.WriteString(s)
	t.WriteByte('\n')
}

// block writes lines exactly, between an empty line before and after, so that a
// user can copy them unchanged. content ends with a line feed.
func (t *text) block(content string) {
	t.WriteByte('\n')
	t.WriteString(content)
	if !strings.HasSuffix(content, "\n") {
		t.WriteByte('\n')
	}
	t.WriteByte('\n')
}

// modeStatement is "Mode" of PLAT-DATA-45.
func (t *text) modeStatement(repo Repository) {
	switch repo.VerificationMode {
	case ModeObserve:
		t.line("Verification mode observe: verification is not enforced on this instance, and this registration blocks nothing.")
		if len(repo.EnforceWouldBlock) > 0 {
			t.line("On an instance in the mode enforce, this registration would block: " + Plain(strings.Join(repo.EnforceWouldBlock, ", ")) + ".")
		} else {
			t.line("On an instance in the mode enforce, this registration would block nothing.")
		}
	case ModeEnforce:
		if repo.VerificationState == StateVerified {
			t.line("Verification mode enforce: a Verified registration blocks nothing.")
			return
		}
		t.line("Verification mode enforce: a registration that is not Verified imports nothing except during its grace import, " +
			"and the CI token broker refuses its trusts and imported accounts.")
		if repo.ImportAllowed != nil {
			if *repo.ImportAllowed {
				t.line("This registration imports now, during its grace import.")
			} else {
				t.line("This registration imports nothing now.")
			}
		}
		if repo.VerificationState == StatePending && repo.PendingExpiresAt != "" {
			t.line("This Pending registration expires at " + Plain(repo.PendingExpiresAt) + ".")
		}
	}
}

func (t *text) kindContent(repo Repository, g Guidance) {
	switch g.Kind {
	case KindVerified:
		owners := "none"
		if len(repo.Owners) > 0 {
			owners = Plain(strings.Join(repo.Owners, ", "))
		}
		t.line("Owners: " + owners)
		if repo.VerifiedAt != "" {
			t.line("Verified at: " + Plain(repo.VerifiedAt))
		}
		if repo.VerifiedCommitSHA != "" {
			t.line("Verified commit: " + Plain(repo.VerifiedCommitSHA))
		}
		if g.ViewLink != "" {
			t.line("Open this link to view the registration file at the verified commit, which verified the registration and lists its owners:")
			t.line(g.ViewLink)
		}
		if g.OwnersEditLink != "" {
			t.line("The owners change in the file " + FilePath + " on the default branch " + Plain(repo.ForgeDefaultBranch) +
				". Open this link to edit the file on GitHub:")
			t.line(g.OwnersEditLink)
		}
	case KindClosed:
		if repo.VerificationState == StateSuperseded {
			t.line("This registration is closed: another registration of the repository verified first, so this one cannot verify.")
		} else {
			t.line("This registration is closed: it stayed Pending for 14 days and expired, so it cannot verify. " +
				"A new registration of the repository starts again.")
		}
	case KindDisabled:
		t.line("Verification is disabled on this instance: it has no instance URL, so no registration file can verify this registration.")
	case KindRepositoryProblem:
		t.line("No change of the registration file can verify this registration.")
		t.line("Next step: " + Plain(g.NextStep))
	case KindHidden:
		if g.NoUsername {
			t.line("The registration file content needs the username of the signed-in user as its owner, " +
				"and hsctl does not know it, because the access token has no preferred_username claim.")
		} else {
			t.line("Only the registrant and the owners of this registration see the registration file content.")
		}
	case KindNotReadYet:
		t.line("HyperShell has not read the repository yet, so the registration file content cannot be complete. " +
			"A verification request makes HyperShell read the repository.")
	case KindChangeFile:
		t.changeFile(repo, g)
	case KindAddFile:
		t.addFile(repo, g)
	}
}

func (t *text) owners(g Guidance) {
	t.line("The users that the entry lists become the owners of the registration: " + Plain(strings.Join(g.Owners, ", ")) + ".")
	t.line("The maintainers may change the list to 1 to 20 HyperShell usernames before they commit it.")
}

func (t *text) addFile(repo Repository, g Guidance) {
	t.line("Add the file " + FilePath + " to the default branch " + Plain(repo.ForgeDefaultBranch) +
		" of " + Plain(repo.ForgeFullName) + " with this content:")
	t.block(g.FileContent)
	t.line("Commit message: " + Plain(g.CommitMessage))
	t.line("Open this link to create the file on GitHub with this content and commit message:")
	t.line(g.NewFileLink)
	t.line("A maintainer commits it. A user who cannot push to the repository can propose the file from a fork instead; " +
		"that pull request verifies the registration only when it is merged.")
	t.owners(g)
	if repo.VerificationReason == ReasonAwaitingProof {
		t.line("If the repository already has the file, for example for another HyperShell instance, " +
			"put this entry into spec.registrations instead:")
		t.entryAndLink(g)
	}
}

func (t *text) changeFile(repo Repository, g Guidance) {
	t.line("The default branch has the file " + FilePath + ", and its content does not verify this registration.")
	switch repo.VerificationReason {
	case ReasonInvalidRegistrationFile:
		t.line("The whole file must be a valid registration file. This is an example of a valid file:")
		t.block(g.FileContent)
	case ReasonNoValidOwner:
		t.line("None of the listed owners can own the registration: the list needs HyperShell usernames of people.")
	}
	t.line("Put this entry into spec.registrations:")
	t.entryAndLink(g)
	t.owners(g)
}

func (t *text) entryAndLink(g Guidance) {
	t.block(g.Entry)
	t.line("The entries for other HyperShell instances stay, and an earlier entry for this instance is replaced.")
	t.line("Open this link to view the file on GitHub before you change it:")
	t.line(g.ViewLink)
	t.line("Open this link to edit the file on GitHub:")
	t.line(g.EditLink)
}

// pullRequest is "Pull request" of PLAT-DATA-45.
func (t *text) pullRequest(repo Repository) {
	pr := repo.PullRequest
	if pr == nil {
		return
	}
	s := "Pull request " + strconv.FormatInt(pr.Number, 10) + " is open and adds the registration file"
	if pr.Title != "" {
		s += ": " + Plain(pr.Title)
	}
	if pr.Author != "" {
		s += " (author " + Plain(pr.Author) + ")"
	}
	t.line(s)
	if pr.URL != "" {
		t.line(Plain(pr.URL))
	}
	t.line("Merging the pull request into the default branch verifies the registration at the next check; the pull request alone does not.")
}

// lastCheck is "Last check" of PLAT-DATA-45, with the unanswered verification
// request of "Verification request". A failed check does not change the
// guidance kind, and it is a fault of the read, not of the registration, so no
// line reads as a verification error.
func (t *text) lastCheck(repo Repository) {
	if !repo.ShowsLastCheck() {
		return
	}
	switch reason := repo.LastCheckReason; {
	case repo.LastCheckedAt == "":
		t.line("Last check: HyperShell has not checked the repository yet.")
	case reason == "" || reason == CheckObserved:
		t.line("Last check: " + timeText(repo.LastCheckedAt))
	case reason == CheckForgeUnavailable || reason == CheckForgeCredentialRejected:
		t.line("Last check: " + timeText(repo.LastCheckedAt))
		t.line("HyperShell could not read the repository at that check (reason " + reason + ").")
		if repo.LastCheckMessage != "" {
			t.line("Message: " + Plain(repo.LastCheckMessage))
		}
		if reason == CheckForgeCredentialRejected {
			t.line("The forge rejected the HyperShell forge credential. A platform operator needs to replace it.")
		}
		t.line("The verification state and reason come from the last check that read the repository.")
		t.line("HyperShell tries again at the next check: a verification request, the hourly drift re-check, " +
			"or the end of a forge rate-limit backoff.")
	default:
		t.line("Last check: " + timeText(repo.LastCheckedAt) + " (reason " + Plain(reason) + ")")
	}
	if repo.VerificationRequestUnanswered() {
		t.line("HyperShell has not answered the verification request of " + timeText(repo.VerificationRequestedAt) + " yet.")
	}
}

// timeText writes an RFC 3339 time of the API in UTC to the second, for
// example 2026-12-14T20:54:02Z. A value that is not an RFC 3339 time is
// written as text.
func timeText(v string) string {
	if t, ok := parseTime(v); ok {
		return t.UTC().Format(time.RFC3339)
	}
	return Plain(v)
}

// Plain writes each Unicode control character (general category Cc) and each
// bidirectional formatting character of v as U+FFFD, so that a value from the
// forge or the API cannot control the terminal (PLAT-DATA-45, "Pull request").
func Plain(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cc, r) || isBidi(r) {
			return unicode.ReplacementChar
		}
		return r
	}, v)
}

func isBidi(r rune) bool {
	switch {
	case r == 0x061C, r == 0x200E, r == 0x200F:
		return true
	case r >= 0x202A && r <= 0x202E:
		return true
	case r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}
