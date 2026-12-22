package repositories

import (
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
	out.VerificationRequestAnsweredAt = *openapi.NewNullableTime(r.VerificationRequestAnsweredAt)
	out.LastCheckedAt = *openapi.NewNullableTime(r.LastCheckedAt)
	out.LastCheckReason = openapi.PtrString(r.LastCheckReason)
	out.LastCheckMessage = openapi.PtrString(r.LastCheckMessage)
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
// delete removes"). counts, gateways, platform_service_accounts, and sources
// are always present, also when empty.
func PresentImportedResources(impact *DeleteImpact, repositoryName string) *openapi.RepositoryImportedResources {
	out := &openapi.RepositoryImportedResources{
		Counts:                  map[string]int32{},
		Gateways:                []string{},
		PlatformServiceAccounts: []string{},
		Sources:                 []openapi.RepositoryImportedResourceSource{},
	}
	if impact == nil {
		return out
	}
	for kind, n := range impact.Counts {
		if n > 0 {
			out.Counts[kind] = int32(n)
		}
	}
	out.Total = int32(impact.Total)
	out.Gateways = firstNames(impact.Gateways)
	out.PlatformServiceAccounts = firstNames(impact.PlatformServiceAccounts)
	out.Sources = append(presentSources(kindGateway, out.Gateways, impact.GatewaySources),
		presentSources(kindPlatformServiceAccount, out.PlatformServiceAccounts, impact.AccountSources)...)
	out.RegisteredCiTrusts = int32(impact.RegisteredCITrusts)
	if refusal := impact.Refusal(repositoryName); refusal != "" {
		out.DeleteRefusal = openapi.PtrString(refusal)
	}
	return out
}

// presentSources renders one imported_resources.sources object for each of
// names, in that order (PLAT-DATA-46), with the source_path and
// source_commit_sha of the matching declaration; both are null when the read
// has no declaration of that name.
func presentSources(kind string, names []string, sources []ResourceSource) []openapi.RepositoryImportedResourceSource {
	byName := make(map[string]ResourceSource, len(sources))
	for _, source := range sources {
		if _, seen := byName[source.Name]; !seen {
			byName[source.Name] = source
		}
	}
	out := make([]openapi.RepositoryImportedResourceSource, 0, len(names))
	for _, name := range names {
		source := byName[name]
		out = append(out, openapi.RepositoryImportedResourceSource{
			Kind:            kind,
			Name:            name,
			SourcePath:      *openapi.NewNullableString(source.SourcePath),
			SourceCommitSha: *openapi.NewNullableString(source.SourceCommitSha),
		})
	}
	return out
}
