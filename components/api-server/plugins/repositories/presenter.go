package repositories

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/util"
)

// ConvertRepository converts a REST create body. It takes only the writable
// fields: the API server ignores a client value of a read-only field
// (PLAT-DATA-10).
func ConvertRepository(r openapi.Repository) *Repository {
	return &Repository{
		Meta: api.Meta{
			ID: util.NilToEmptyString(r.Id),
		},
		Name:           r.Name,
		Url:            r.Url,
		Provider:       r.Provider,
		SecretSourceId: util.NilToEmptyString(r.SecretSourceId),
		DefaultBranch:  r.DefaultBranch,
		ImportPath:     r.ImportPath,
	}
}

// view holds the read-time values of a representation (PLAT-DATA-38,
// PLAT-DATA-44): the computed status, the mode, and the instance URL.
type view struct {
	status      repoverify.Status
	hasStatus   bool
	mode        repoverify.Mode
	instanceURL string
}

// viewOf returns the view of r from the computed statuses.
func viewOf(r *Repository, statuses map[string]repoverify.Status, c repoverify.Context) view {
	st, ok := statuses[r.ID]
	return view{status: st, hasStatus: ok, mode: c.Mode, instanceURL: repoverify.Current().InstanceURL}
}

// stateOf is the reported state: the computed state, which reports Expired for
// a Pending registration after pending_expires_at.
func (v view) stateOf(r *Repository) string {
	if v.hasStatus && v.status.State != "" {
		return v.status.State
	}
	return r.VerificationState
}

func (v view) importSource() string {
	if v.hasStatus && v.status.ImportSource != "" {
		return v.status.ImportSource
	}
	return repoverify.ImportNone
}

func (v view) reasonOf(r *Repository) string {
	if v.stateOf(r) == repoverify.StateExpired {
		return repoverify.ReasonExpired
	}
	return r.VerificationReason
}

// shownPullRequest is the pull_request of a representation.
type shownPullRequest struct {
	number int64
	url    string
	title  string
	author string
}

// forgeFullNamePattern is a GitHub repository full name, <owner>/<name>: the
// characters that GitHub allows in an owner and a repository name. The
// pull request URL is built from it, so a value that could leave the
// repository path (a "." or ".." segment, a third segment, "?", "#", "%",
// a backslash, or white space) is never put into a link.
var forgeFullNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// linkableForgeFullName reports whether name is a GitHub full name that a
// pull request URL can be built from.
func linkableForgeFullName(name string) bool {
	if !forgeFullNamePattern.MatchString(name) {
		return false
	}
	repo := name[strings.IndexByte(name, '/')+1:]
	return repo != "." && repo != ".."
}

// pullRequestOf returns the pull request that a representation of r shows
// (PLAT-DATA-38, PLAT-DATA-40 "Pull request"): none in the state Verified,
// none without a stored number, and none without a forge_full_name of the
// form <owner>/<name>, from which the URL is built at read time so that a
// rename shows the current name.
func pullRequestOf(r *Repository, v view) (shownPullRequest, bool) {
	if r.PullRequestNumber == nil || !linkableForgeFullName(r.ForgeFullName) || v.stateOf(r) == repoverify.StateVerified {
		return shownPullRequest{}, false
	}
	out := shownPullRequest{
		number: *r.PullRequestNumber,
		url:    "https://github.com/" + r.ForgeFullName + "/pull/" + strconv.FormatInt(*r.PullRequestNumber, 10),
	}
	if r.PullRequestTitle != nil {
		out.title = *r.PullRequestTitle
	}
	if r.PullRequestAuthor != nil {
		out.author = *r.PullRequestAuthor
	}
	return out, true
}

// PresentRepository renders the REST representation. withChallenge is the
// challenge visibility rule of PLAT-DATA-41.
func PresentRepository(r *Repository, v view, withChallenge bool) openapi.Repository {
	reference := presenters.PresentReference(r.ID, r)
	// secret_source_id is optional: present it only when set so a public repository
	// (no credential) serializes without the field.
	var secretSourceID *string
	if r.SecretSourceId != "" {
		secretSourceID = openapi.PtrString(r.SecretSourceId)
	}
	owners := repoverify.ParseOwners(r.Owners)
	if owners == nil {
		owners = []string{}
	}
	wouldBlock := []string{}
	if v.hasStatus && v.status.EnforceWouldBlock != nil {
		wouldBlock = v.status.EnforceWouldBlock
	}
	out := openapi.Repository{
		Id:                 reference.Id,
		Kind:               reference.Kind,
		Href:               reference.Href,
		CreatedAt:          openapi.PtrTime(r.CreatedAt),
		UpdatedAt:          openapi.PtrTime(r.UpdatedAt),
		Name:               r.Name,
		Url:                r.Url,
		Provider:           r.Provider,
		SecretSourceId:     secretSourceID,
		DefaultBranch:      r.DefaultBranch,
		ImportPath:         r.ImportPath,
		Status:             r.Status,
		ForgeRepositoryId:  openapi.PtrString(r.ForgeRepositoryID),
		ForgeOwnerId:       openapi.PtrString(r.ForgeOwnerID),
		ForgeFullName:      openapi.PtrString(r.ForgeFullName),
		ForgeDefaultBranch: openapi.PtrString(r.ForgeDefaultBranch),
		Registrant:         openapi.PtrString(r.Registrant),
		Owners:             owners,
		VerificationState:  openapi.PtrString(v.stateOf(r)),
		VerificationReason: openapi.PtrString(v.reasonOf(r)),
		ChallengeId:        openapi.PtrString(repoverify.ChallengeID(r.ID)),
		InstanceUrl:        openapi.PtrString(v.instanceURL),
		VerifiedCommitSha:  openapi.PtrString(r.VerifiedCommitSha),
		ImportSource:       openapi.PtrString(v.importSource()),
		ImportAllowed:      openapi.PtrBool(v.importSource() != repoverify.ImportNone),
		VerificationMode:   openapi.PtrString(string(v.mode)),
		EnforceWouldBlock:  wouldBlock,
	}
	if withChallenge {
		out.Challenge = openapi.PtrString(r.Challenge)
	}
	var expires *openapi.NullableTime
	if v.hasStatus {
		expires = openapi.NewNullableTime(v.status.PendingExpiresAt)
	} else {
		expires = openapi.NewNullableTime(nil)
	}
	out.PendingExpiresAt = *expires
	out.VerifiedAt = *openapi.NewNullableTime(r.VerifiedAt)
	out.VerificationRequestedAt = *openapi.NewNullableTime(r.VerificationRequestedAt)
	if p, ok := pullRequestOf(r, v); ok {
		pr := openapi.RepositoryPullRequest{
			Number: openapi.PtrInt64(p.number),
			Url:    openapi.PtrString(p.url),
			Title:  openapi.PtrString(p.title),
			Author: openapi.PtrString(p.author),
		}
		out.PullRequest = *openapi.NewNullableRepositoryPullRequest(&pr)
	} else {
		out.PullRequest = *openapi.NewNullableRepositoryPullRequest(nil)
	}
	return out
}
