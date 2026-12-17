package repositories

import (
	stderrors "errors"
	"fmt"
	"sort"
	"strings"
)

// Reason prefixes of the REST errors of a Repository delete (PLAT-DATA-46).
const (
	inUseReasonPrefix            = "repository_in_use: "
	deleteIncompleteReasonPrefix = "repository_delete_incomplete: "
)

// Kind names of the resources that a Repository delete removes (PLAT-DATA-46).
const (
	kindCITrust                = "CITrust"
	kindPlatformServiceAccount = "PlatformServiceAccount"
	kindGateway                = "Gateway"
	kindSandboxTemplate        = "SandboxTemplate"
	kindProviderSpec           = "ProviderSpec"
	kindProviderBinding        = "ProviderBinding"
	kindInferenceRoute         = "InferenceRoute"
	kindSecretSource           = "SecretSource"
)

// removalOrder is the order in which a Repository delete removes its imported
// resources: a resource before every resource that it references
// (PLAT-DATA-46, "Removal"). A CITrust references a Gateway; an InferenceRoute
// references a ProviderBinding; a ProviderBinding references a ProviderSpec
// and a SecretSource.
var removalOrder = []string{
	kindCITrust,
	kindPlatformServiceAccount,
	kindGateway,
	kindSandboxTemplate,
	kindInferenceRoute,
	kindProviderBinding,
	kindProviderSpec,
	kindSecretSource,
}

// refusalListLimit is the most names that a refusal sentence and the name
// lists of imported_resources show (PLAT-DATA-46).
const refusalListLimit = 10

// NamedResource is a resource by ID and name.
type NamedResource struct {
	ID   string `gorm:"column:id"`
	Name string `gorm:"column:name"`
}

// ImportedResource is a live resource whose repository_id names a Repository.
// SourcePath and SourceCommitSha are its declaration (PLAT-DATA-11); the full
// read of a delete does not select them, so they are nil there.
type ImportedResource struct {
	Kind            string  `gorm:"column:kind"`
	ID              string  `gorm:"column:id"`
	Name            string  `gorm:"column:name"`
	SourcePath      *string `gorm:"column:source_path"`
	SourceCommitSha *string `gorm:"column:source_commit_sha"`
}

// ResourceSource is the declaration of one imported resource that the read of
// a Repository names (PLAT-DATA-46, imported_resources.sources).
type ResourceSource struct {
	Name            string  `gorm:"column:name"`
	SourcePath      *string `gorm:"column:source_path"`
	SourceCommitSha *string `gorm:"column:source_commit_sha"`
}

// SoleOwnerAccount is an imported PlatformServiceAccount that is the only
// gateway:owner of Gateways gateways (PLAT-PSA-13).
type SoleOwnerAccount struct {
	Name     string `gorm:"column:name"`
	Gateways int    `gorm:"column:gateways"`
}

// DeleteImpact is what a delete of a Repository removes, and what would refuse
// it, at the time of the read (PLAT-DATA-46).
type DeleteImpact struct {
	// Resources are all the imported resources, in removal order. Only the
	// delete reads them; the summary of a read (DeleteImpactSummary) leaves
	// Resources nil and carries the counts and names below.
	Resources []ImportedResource
	// Total is the number of imported resources, and Counts that number for
	// each Kind; a Kind with none is absent.
	Total  int64
	Counts map[string]int64
	// Gateways and PlatformServiceAccounts are the names of the imported
	// resources of those Kinds, in ascending order, at most refusalListLimit.
	Gateways                []string
	PlatformServiceAccounts []string
	// GatewaySources and AccountSources are the declarations of the resources
	// that Gateways and PlatformServiceAccounts name, in the same order
	// (PLAT-DATA-46, imported_resources.sources).
	GatewaySources []ResourceSource
	AccountSources []ResourceSource
	// Runtimes are the AgentRuntimes that reference the Repository, in
	// ascending order of name, at most refusalListLimit; RuntimeTotal counts
	// them all.
	Runtimes     []NamedResource
	RuntimeTotal int64
	// SoleOwners are the imported accounts that are the only owner of a
	// gateway, in ascending order of name, at most refusalListLimit;
	// SoleOwnerTotal counts them all.
	SoleOwners     []SoleOwnerAccount
	SoleOwnerTotal int64
	// RegisteredCITrusts counts the CITrusts that the Repository did not
	// import and whose registered_repository_id names it.
	RegisteredCITrusts int64
}

// NewDeleteImpact builds the DeleteImpact of full lists: resources in removal
// order, the counts, and the bounded name lists.
func NewDeleteImpact(resources []ImportedResource, runtimes []NamedResource, soleOwners []SoleOwnerAccount, registeredCITrusts int64) *DeleteImpact {
	out := &DeleteImpact{
		Resources:          sortForRemoval(resources),
		Total:              int64(len(resources)),
		Counts:             map[string]int64{},
		RuntimeTotal:       int64(len(runtimes)),
		SoleOwnerTotal:     int64(len(soleOwners)),
		RegisteredCITrusts: registeredCITrusts,
	}
	var gateways, accounts []ResourceSource
	for _, r := range resources {
		out.Counts[r.Kind]++
		source := ResourceSource{Name: r.Name, SourcePath: r.SourcePath, SourceCommitSha: r.SourceCommitSha}
		switch r.Kind {
		case kindGateway:
			gateways = append(gateways, source)
		case kindPlatformServiceAccount:
			accounts = append(accounts, source)
		}
	}
	out.GatewaySources = firstSources(gateways)
	out.AccountSources = firstSources(accounts)
	out.Gateways = sourceNames(out.GatewaySources)
	out.PlatformServiceAccounts = sourceNames(out.AccountSources)
	out.Runtimes = firstRuntimes(runtimes)
	out.SoleOwners = firstSoleOwners(soleOwners)
	return out
}

// Refusal is the text of the delete refusal after the repository_in_use
// prefix, or "" when no refusal applies.
func (i *DeleteImpact) Refusal(repositoryName string) string {
	return deleteRefusalOfTotals(repositoryName, i.Runtimes, i.RuntimeTotal, i.SoleOwners, i.SoleOwnerTotal)
}

// firstNames returns the names in ascending order, at most refusalListLimit.
func firstNames(names []string) []string {
	sorted := append([]string{}, names...)
	sort.Strings(sorted)
	return sorted[:min(len(sorted), refusalListLimit)]
}

// firstSources returns the sources in ascending order of name, at most
// refusalListLimit, as firstNames orders the names.
func firstSources(sources []ResourceSource) []ResourceSource {
	sorted := append([]ResourceSource{}, sources...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	return sorted[:min(len(sorted), refusalListLimit)]
}

// sourceNames returns the names of sources, in their order.
func sourceNames(sources []ResourceSource) []string {
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		names = append(names, source.Name)
	}
	return names
}

// firstRuntimes returns the runtimes in ascending order of name, then ID, at
// most refusalListLimit.
func firstRuntimes(runtimes []NamedResource) []NamedResource {
	sorted := append([]NamedResource(nil), runtimes...)
	sort.SliceStable(sorted, func(a, b int) bool {
		if sorted[a].Name != sorted[b].Name {
			return sorted[a].Name < sorted[b].Name
		}
		return sorted[a].ID < sorted[b].ID
	})
	return sorted[:min(len(sorted), refusalListLimit)]
}

// firstSoleOwners returns the accounts in ascending order of name, at most
// refusalListLimit.
func firstSoleOwners(soleOwners []SoleOwnerAccount) []SoleOwnerAccount {
	sorted := append([]SoleOwnerAccount(nil), soleOwners...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Name < sorted[b].Name })
	return sorted[:min(len(sorted), refusalListLimit)]
}

// errRemovalPending reports that the removal of an imported resource started
// but is not complete yet (a PlatformServiceAccount with status deleting).
var errRemovalPending = stderrors.New("removal pending")

// errImportLockBusy reports that a delete of the Repository holds its import
// lock, so an import write may not run now.
var errImportLockBusy = stderrors.New("a delete of the repository is in progress")

// errDeleteInProgress reports that another delete of the Repository holds its
// import lock. The second delete does not wait for it (PLAT-DATA-46,
// "Incomplete delete").
var errDeleteInProgress = stderrors.New("another delete of the repository is in progress")

// errNoTransaction reports a lock request outside a transaction.
var errNoTransaction = stderrors.New("the import lock needs a transaction")

// deleteRefusal builds the text of the refusals of PLAT-DATA-46 after the
// repository_in_use prefix: one sentence for each refusal that applies. The
// 409 of a delete and delete_refusal of imported_resources both use it, so the
// two texts are the same. It names no gateway (PLAT-PSA-13).
func deleteRefusal(repositoryName string, runtimes []NamedResource, soleOwners []SoleOwnerAccount) string {
	return deleteRefusalOfTotals(repositoryName, runtimes, int64(len(runtimes)), soleOwners, int64(len(soleOwners)))
}

// deleteRefusalOfTotals is deleteRefusal for lists that may be cut: runtimes
// and soleOwners hold at least the first names, and runtimeTotal and
// soleOwnerTotal count them all, for the "and <n> more" of each sentence.
func deleteRefusalOfTotals(repositoryName string, runtimes []NamedResource, runtimeTotal int64, soleOwners []SoleOwnerAccount, soleOwnerTotal int64) string {
	subject := repositoryName
	if subject == "" {
		subject = "The repository"
	}
	var sentences []string
	if runtimeTotal > 0 && len(runtimes) > 0 {
		shown := firstRuntimes(runtimes)
		names := make([]string, 0, len(shown))
		for _, r := range shown {
			names = append(names, fmt.Sprintf("%s (%s)", r.Name, r.ID))
		}
		sentences = append(sentences, fmt.Sprintf("%s is referenced by agent runtimes %s.",
			subject, joinWithMore(names, int(max(runtimeTotal, int64(len(runtimes)))-int64(len(names))))))
	}
	if soleOwnerTotal > 0 && len(soleOwners) > 0 {
		shown := firstSoleOwners(soleOwners)
		names := make([]string, 0, len(shown))
		for _, a := range shown {
			unit := "gateways"
			if a.Gateways == 1 {
				unit = "gateway"
			}
			names = append(names, fmt.Sprintf("%s (only owner of %d %s)", a.Name, a.Gateways, unit))
		}
		sentences = append(sentences, fmt.Sprintf("%s imported platform service accounts that are the only owner of gateways: %s.",
			subject, joinWithMore(names, int(max(soleOwnerTotal, int64(len(soleOwners)))-int64(len(names))))))
	}
	return strings.Join(sentences, " ")
}

// joinWithMore joins names with ", " and adds "and <n> more" when more names
// were left out.
func joinWithMore(names []string, more int) string {
	out := strings.Join(names, ", ")
	if more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}

// sortForRemoval orders resources by removalOrder, then by name and ID.
func sortForRemoval(resources []ImportedResource) []ImportedResource {
	rank := make(map[string]int, len(removalOrder))
	for i, k := range removalOrder {
		rank[k] = i
	}
	out := append([]ImportedResource(nil), resources...)
	sort.SliceStable(out, func(a, b int) bool {
		ra, okA := rank[out[a].Kind]
		rb, okB := rank[out[b].Kind]
		if !okA {
			ra = len(removalOrder)
		}
		if !okB {
			rb = len(removalOrder)
		}
		if ra != rb {
			return ra < rb
		}
		if out[a].Name != out[b].Name {
			return out[a].Name < out[b].Name
		}
		return out[a].ID < out[b].ID
	})
	return out
}
