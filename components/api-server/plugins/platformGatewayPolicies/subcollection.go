package platformGatewayPolicies

import (
	"net/url"

	"github.com/openshift-online/hypershell/components/api-server/pkg/subcollection"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// The sub-collection parameters and search language are shared by every
// sub-collection (STD-API-02); see pkg/subcollection.
type (
	orderTerm          = subcollection.OrderTerm
	searchTerm         = subcollection.SearchTerm
	searchNode         = subcollection.SearchNode
	subCollectionQuery = subcollection.Query
	subCollectionSpec  = subcollection.Spec
)

// gatewaysSubCollection is the policy gateways sub-collection (PLAT-PGP-23).
var gatewaysSubCollection = subCollectionSpec{
	Sortable: map[string]bool{
		"gateway_name": true, "gateway_id": true, "condition": true,
		"would_reject_24h": true, "updated_at": true,
	},
	Searchable:     map[string]bool{"gateway_id": true, "gateway_name": true, "condition": true},
	DefaultOrderBy: []orderTerm{{Field: "gateway_name"}},
}

// findingsSubCollection is the per-policy findings sub-collection
// (PLAT-PGP-21): occurred_at is the only sortable field and no field is
// searchable.
var findingsSubCollection = subCollectionSpec{
	Sortable:       map[string]bool{"occurred_at": true},
	Searchable:     map[string]bool{},
	DefaultOrderBy: []orderTerm{{Field: "occurred_at", Desc: true}},
}

// parseSubCollectionQuery validates page, size, orderBy, and search against
// spec. Every rejection is a 400 that names the parameter (STD-API-02).
func parseSubCollectionQuery(q url.Values, spec subCollectionSpec) (subCollectionQuery, *errors.ServiceError) {
	return subcollection.Parse(q, spec)
}
