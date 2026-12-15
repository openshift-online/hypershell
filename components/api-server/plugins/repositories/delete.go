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
type ImportedResource struct {
	Kind string `gorm:"column:kind"`
	ID   string `gorm:"column:id"`
	Name string `gorm:"column:name"`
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
	// Resources are the imported resources, in removal order.
	Resources []ImportedResource
	// Runtimes are the AgentRuntimes that reference the Repository, in
	// ascending order of name.
	Runtimes []NamedResource
	// SoleOwners are the imported accounts that are the only owner of a
	// gateway, in ascending order of name.
	SoleOwners []SoleOwnerAccount
	// RegisteredCITrusts counts the CITrusts that the Repository did not
	// import and whose registered_repository_id names it.
	RegisteredCITrusts int64
}

// Refusal is the text of the delete refusal after the repository_in_use
// prefix, or "" when no refusal applies.
func (i *DeleteImpact) Refusal(repositoryName string) string {
	return deleteRefusal(repositoryName, i.Runtimes, i.SoleOwners)
}

// errRemovalPending reports that the removal of an imported resource started
// but is not complete yet (a PlatformServiceAccount with status deleting).
var errRemovalPending = stderrors.New("removal pending")

// errImportLockBusy reports that a delete of the Repository holds its import
// lock, so an import write may not run now.
var errImportLockBusy = stderrors.New("a delete of the repository is in progress")

// errNoTransaction reports a lock request outside a transaction.
var errNoTransaction = stderrors.New("the import lock needs a transaction")

// deleteRefusal builds the text of the refusals of PLAT-DATA-46 after the
// repository_in_use prefix: one sentence for each refusal that applies. The
// 409 of a delete and delete_refusal of imported_resources both use it, so the
// two texts are the same. It names no gateway (PLAT-PSA-13).
func deleteRefusal(repositoryName string, runtimes []NamedResource, soleOwners []SoleOwnerAccount) string {
	subject := repositoryName
	if subject == "" {
		subject = "The repository"
	}
	var sentences []string
	if len(runtimes) > 0 {
		sorted := append([]NamedResource(nil), runtimes...)
		sort.SliceStable(sorted, func(a, b int) bool {
			if sorted[a].Name != sorted[b].Name {
				return sorted[a].Name < sorted[b].Name
			}
			return sorted[a].ID < sorted[b].ID
		})
		names := make([]string, 0, refusalListLimit)
		for _, r := range sorted[:min(len(sorted), refusalListLimit)] {
			names = append(names, fmt.Sprintf("%s (%s)", r.Name, r.ID))
		}
		sentences = append(sentences, fmt.Sprintf("%s is referenced by agent runtimes %s.",
			subject, joinWithMore(names, len(sorted)-len(names))))
	}
	if len(soleOwners) > 0 {
		sorted := append([]SoleOwnerAccount(nil), soleOwners...)
		sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Name < sorted[b].Name })
		names := make([]string, 0, refusalListLimit)
		for _, a := range sorted[:min(len(sorted), refusalListLimit)] {
			unit := "gateways"
			if a.Gateways == 1 {
				unit = "gateway"
			}
			names = append(names, fmt.Sprintf("%s (only owner of %d %s)", a.Name, a.Gateways, unit))
		}
		sentences = append(sentences, fmt.Sprintf("%s imported platform service accounts that are the only owner of gateways: %s.",
			subject, joinWithMore(names, len(sorted)-len(names))))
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
