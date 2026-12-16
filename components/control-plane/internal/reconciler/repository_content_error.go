package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// The content line of the Repository status (platform-service-accounts.spec.md,
// PLAT-PSA-27, "Import errors", "Content line"): a pass of a Repository whose
// import is allowed and that cannot read or render the content that its
// import_source selects writes one line that says so, in place of the value of
// an earlier pass, so the owners see the failure in hsctl and the web console
// and not only in the controller log.
const (
	// repositoryKind is the subject of a content line.
	repositoryKind = "Repository"
	// contentOpFetch is the operation of a failed read of the content
	// (data-model.spec.md, PLAT-DATA-11 step 2).
	contentOpFetch = "fetch"
	// contentOpRender is the operation of a failed render of the content, or
	// of a rendered declaration that the import cannot take (PLAT-DATA-11
	// step 3).
	contentOpRender = "render"
)

// contentStatusLine renders the content line `Repository: import_error:
// <operation> failed`, followed by ` at <commit>` when commit is the 40-hex
// commit that the pass read, and by `: <message>` when the sanitized message of
// cause is not empty. The commit stays outside the message, because the
// redaction of the message removes a 40-hex run.
func contentStatusLine(operation, commit, message string) string {
	line := fmt.Sprintf("%s: %s: %s failed", repositoryKind, psaReasonImportError, operation)
	if commitSHAPattern.MatchString(commit) {
		line += " at " + commit
	}
	if message != "" {
		line += ": " + message
	}
	return line
}

// contentFailed ends a pass whose read or render of the content failed. A
// refused import (import_allowed false) leaves the status unchanged and returns
// the failure as before: it stops no import, and the verification state tells
// the registrant what to do (PLAT-PSA-27, "Refused import"). Otherwise the
// failure is logged once with its fields and written to the status as the one
// content line, only when the value changes (PLAT-PSA-27, "Status format"). The
// pass imports and prunes nothing. In both cases the pass drops the revision
// of an earlier successful import, so the next pass reads the content again,
// also at that revision, and replaces the line when the cause is gone
// (PLAT-PSA-27, "Re-evaluation").
func (r *RepositoryReconciler) contentFailed(ctx context.Context, repo *pb.Repository, operation, commit string, cause error) error {
	repoID := repo.GetMetadata().GetId()
	r.forgetRevision(repoID)
	if importRefused(repo) {
		return fmt.Errorf("%s import subtree: %w", operation, cause)
	}
	message := sanitizeImportErrorMessage(cause.Error())
	// Logged here once, with the sanitized message; the pass error does not
	// repeat it, so the caller's log of the pass holds no second copy
	// (PLAT-PSA-27, "Logs"; SEC-STD-01).
	slog.WarnContext(ctx, "Repository import: content import error",
		"repository_id", repoID,
		"operation", operation,
		"message", message)
	passErr := fmt.Errorf("import content: %s failed, written to the Repository status", operation)

	next := contentStatusLine(operation, commit, message)
	if next == repo.GetStatus() {
		return passErr
	}
	if _, err := r.repos.UpdateRepository(withOwnership(ctx, repoID), &pb.UpdateRepositoryRequest{Id: repoID, Status: &next}); err != nil {
		if r.deletedDuringPass(ctx, repoID, []error{err}, nil) {
			// The Repository was deleted while the pass ran: the pass ends
			// with no retry, and the status write is no import failure
			// (CTRL-CORE-06.35).
			slog.InfoContext(ctx, "Repository import: the Repository was deleted during the pass, ending it",
				"name", repo.GetName(),
				"repository_id", repoID)
			return errRepositoryDeleted
		}
		return errors.Join(fmt.Errorf("import content: %s failed", operation), fmt.Errorf("write repository status: %w", err))
	}
	return passErr
}
