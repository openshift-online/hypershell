package extsearch

import (
	"context"
	"reflect"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/generic"
)

// validatingService wraps the upstream generic list service and rejects a list
// request whose `search=` filter names an unknown column, or, for an extension
// Kind, whose `search=` or `orderBy=` names a field that is not searchable
// (STD-API-04), BEFORE the clause is compiled into SQL. Centralizing the guard here (rather than in each Kind's List
// handler) means every Kind - core and extension - is protected uniformly and a
// new Kind cannot omit it: it obtains its generic service from Service below,
// which always returns this wrapper (issue #871, SDLC-CONF-13).
type validatingService struct {
	inner services.GenericService
}

var _ services.GenericService = &validatingService{}

// NewValidatingService wraps a generic list service with search-column
// validation. It returns nil when inner is nil so a missing registration surfaces
// identically to the unwrapped path.
func NewValidatingService(inner services.GenericService) services.GenericService {
	if inner == nil {
		return nil
	}
	return &validatingService{inner: inner}
}

// List validates the search filter and the orderBy terms against the element
// type of resourceList, then delegates to the wrapped service. resourceList is a
// pointer to a slice of the Kind's model (for example *[]CIProvider or
// *[]*CIProvider); the element type is derived by reflection, mirroring how the
// upstream generic service determines the resource type, so no caller needs to
// pass the model explicitly.
//
// For an extension Kind, search and orderBy accept only the Kind's searchable
// fields (STD-API-04). For a core Kind, a search may name any column of the
// model (SDLC-CONF-13) except the Kind's SearchDisallowedFields, which search
// and orderBy refuse in every letter case (PLAT-DATA-41); the upstream service
// also checks orderBy.
func (s *validatingService) List(ctx context.Context, username string, args *services.ListArguments, resourceList interface{}) (*api.PagingMeta, *errors.ServiceError) {
	if args != nil && (args.Search != "" || len(args.OrderBy) > 0) {
		// An extension Kind is always identified by its model type, and every
		// extension Kind lists into a *[]T, the only shape the upstream generic
		// service can list (it answers 500 for any other). modelStructType also
		// classifies *[]*T, so a future handler that used it would still be
		// checked. So the fail-open branch below can never skip the STD-API-04
		// check for an extension Kind.
		//
		// For any other shape, search-column validation is a best-effort defense
		// that upgrades a bad search column from a transaction-poisoning 500 to a
		// clean 400. It must never DOWNGRADE availability: if the resource list
		// shape cannot be classified for reflection, fail OPEN and delegate the
		// List unchanged rather than turning an otherwise-valid request into a 500
		// (FINDING 5).
		if modelType, ok := modelStructType(resourceList); ok {
			if kind, isExt := kindOf(modelType); isExt {
				if serr := kind.validate(args); serr != nil {
					return nil, serr
				}
			} else {
				model := reflect.New(modelType).Interface()
				if serr := ValidateOrderBy(args.OrderBy, model); serr != nil {
					return nil, serr
				}
				if args.Search != "" {
					if serr := ValidateSearchColumns(args.Search, model); serr != nil {
						return nil, serr
					}
				}
			}
		}
	}
	return s.inner.List(ctx, username, args, resourceList)
}

// modelStructType returns the model struct type of a `*[]T` or `*[]*T` resource
// list and ok=true. When resourceList is not a pointer to a slice of (pointers
// to) structs its shape cannot be classified for reflection; it returns
// ok=false so the caller can fail OPEN (delegate the List without column
// validation) rather than turn a valid request into a 500. The shape mismatch
// is not an error here (FINDING 5).
func modelStructType(resourceList interface{}) (reflect.Type, bool) {
	t := reflect.TypeOf(resourceList)
	if t == nil || t.Kind() != reflect.Pointer {
		return nil, false
	}
	slice := t.Elem()
	if slice.Kind() != reflect.Slice {
		return nil, false
	}
	elem := slice.Elem()
	for elem.Kind() == reflect.Pointer {
		elem = elem.Elem()
	}
	if elem.Kind() != reflect.Struct {
		return nil, false
	}
	return elem, true
}

// Service returns the shared generic list service wrapped with search-column
// validation. Every HyperShell plugin MUST obtain its generic service here (not
// directly from the upstream generic plugin) so that no list path - core or
// extension, REST or gRPC - can reach SQL with an unverified search column
// (issue #871, SDLC-CONF-13).
func Service(s *environments.Services) services.GenericService {
	return NewValidatingService(generic.Service(s))
}
