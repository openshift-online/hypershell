package repositories

import (
	"sort"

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
	if r.PullRequestNumber != nil && r.PullRequestUrl != nil && v.stateOf(r) != repoverify.StateVerified {
		// title and author are untrusted plain text from the forge
		// (PLAT-DATA-40, "Pull request detection").
		pr := openapi.RepositoryPullRequest{
			Number: openapi.PtrInt64(*r.PullRequestNumber),
			Url:    openapi.PtrString(*r.PullRequestUrl),
			Title:  openapi.PtrString(derefString(r.PullRequestTitle)),
			Author: openapi.PtrString(derefString(r.PullRequestAuthor)),
		}
		out.PullRequest = *openapi.NewNullableRepositoryPullRequest(&pr)
	} else {
		out.PullRequest = *openapi.NewNullableRepositoryPullRequest(nil)
	}
	return out
}

// ImportSourceOf returns the import_source that the representation of r shows
// (PLAT-DATA-44, "Import source"), from the computed statuses. The import gate
// of SEC-RBAC-09 reads it, so the gate and the representation agree.
func ImportSourceOf(r *Repository, statuses map[string]repoverify.Status, c repoverify.Context) string {
	return viewOf(r, statuses, c).importSource()
}

// PresentImportedResources renders imported_resources (PLAT-DATA-46, "What a
// delete removes"). counts, gateways, and platform_service_accounts are always
// present, also when empty.
func PresentImportedResources(impact *DeleteImpact, repositoryName string) *openapi.RepositoryImportedResources {
	out := &openapi.RepositoryImportedResources{
		Counts:                  map[string]int32{},
		Gateways:                []string{},
		PlatformServiceAccounts: []string{},
	}
	if impact == nil {
		return out
	}
	var gateways, accounts []string
	for _, r := range impact.Resources {
		out.Counts[r.Kind]++
		switch r.Kind {
		case kindGateway:
			gateways = append(gateways, r.Name)
		case kindPlatformServiceAccount:
			accounts = append(accounts, r.Name)
		}
	}
	out.Total = int32(len(impact.Resources))
	out.Gateways = firstNames(gateways)
	out.PlatformServiceAccounts = firstNames(accounts)
	out.RegisteredCiTrusts = int32(impact.RegisteredCITrusts)
	if refusal := impact.Refusal(repositoryName); refusal != "" {
		out.DeleteRefusal = openapi.PtrString(refusal)
	}
	return out
}

// firstNames returns the names in ascending order, at most refusalListLimit.
func firstNames(names []string) []string {
	sorted := append([]string{}, names...)
	sort.Strings(sorted)
	return sorted[:min(len(sorted), refusalListLimit)]
}
