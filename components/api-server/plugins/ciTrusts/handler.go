package ciTrusts

import (
	"math"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/handlers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type ciTrustHandler struct {
	service    CITrustService
	generic    services.GenericService
	authorizer *tenancyAuthorizer
}

func NewCITrustHandler(service CITrustService, generic services.GenericService, authorizer *tenancyAuthorizer) *ciTrustHandler {
	return &ciTrustHandler{service: service, generic: generic, authorizer: authorizer}
}

// gatewayIDSearchFilter builds a TSL search clause confining a CITrust listing to
// the given referenced gateways, mirroring the gateways plugin's visibility
// filter so the scope is applied in the query rather than after pagination.
func gatewayIDSearchFilter(gatewayIDs []string) string {
	quoted := make([]string, len(gatewayIDs))
	for i, id := range gatewayIDs {
		quoted[i] = "'" + id + "'"
	}
	return "gateway_id in (" + strings.Join(quoted, ",") + ")"
}

// emptyCITrustList is the zero-item page returned when the caller may read no
// gateway's trusts, so the listing discloses neither items nor a global count.
func emptyCITrustList(page int) openapi.CITrustList {
	kindStr := "CITrustList"
	pageVal := int32(page)
	zero := int32(0)
	return openapi.CITrustList{
		Kind:  &kindStr,
		Page:  &pageVal,
		Size:  &zero,
		Total: &zero,
		Items: []openapi.CITrust{},
	}
}

func (h *ciTrustHandler) List(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			listArgs := services.NewListArguments(r.URL.Query())
			// Tenancy: confine the listing to the gateways the caller may read
			// (owner/admin/viewer on the referenced gateway, or platform:admin) by
			// scoping the query, so paging and the reported Total stay within the
			// caller's tenancy and one gateway's tenant cannot enumerate another's
			// trusts (SEC-RBAC-22.05).
			scopeIDs, unrestricted, scopeErr := h.authorizer.readableGatewayScope(ctx)
			if scopeErr != nil {
				return nil, scopeErr
			}
			if !unrestricted && len(scopeIDs) == 0 {
				return emptyCITrustList(listArgs.Page), nil
			}
			if !unrestricted {
				filter := gatewayIDSearchFilter(scopeIDs)
				if listArgs.Search != "" {
					listArgs.Search = "(" + listArgs.Search + ") and " + filter
				} else {
					listArgs.Search = filter
				}
			}
			var items []CITrust
			paging, err := h.generic.List(ctx, "id", listArgs, &items)
			if err != nil {
				return nil, err
			}
			kindStr := "CITrustList"
			pageVal := int32(paging.Page)
			sizeVal := int32(paging.Size)
			totalVal := int32(paging.Total)
			list := openapi.CITrustList{
				Kind:  &kindStr,
				Page:  &pageVal,
				Size:  &sizeVal,
				Total: &totalVal,
				Items: []openapi.CITrust{},
			}
			ptrs := make([]*CITrust, len(items))
			for i := range items {
				ptrs[i] = &items[i]
			}
			if svcErr := h.service.Annotate(ctx, ptrs...); svcErr != nil {
				return nil, svcErr
			}
			for i := range items {
				list.Items = append(list.Items, PresentCITrust(&items[i]))
			}
			if listArgs.Fields != nil {
				filteredItems, err := presenters.SliceFilter(listArgs.Fields, list.Items)
				if err != nil {
					return nil, err
				}
				return filteredItems, nil
			}
			return list, nil
		},
	}
	handlers.HandleList(w, r, cfg)
}

func (h *ciTrustHandler) Get(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			item, err := h.service.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			// Tenancy: a caller with no owner/admin/viewer binding on the referenced
			// gateway (and no platform:admin) is masked as 404 (SEC-RBAC-22).
			if svcErr := h.authorizer.authorizeRead(ctx, item.GatewayID); svcErr != nil {
				return nil, svcErr
			}
			return PresentCITrust(item), nil
		},
	}
	handlers.HandleGet(w, r, cfg)
}

func (h *ciTrustHandler) Create(w http.ResponseWriter, r *http.Request) {
	var resource openapi.CITrust
	cfg := &handlers.HandlerConfig{
		Body: &resource,
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			item := ConvertCITrust(resource)
			// Tenancy: the caller must manage the gateway the trust references
			// (gateway:owner/admin, or platform:admin) before the trust is created.
			// The gateway id comes from the request body on create (SEC-RBAC-22).
			if svcErr := h.authorizer.authorizeCreate(ctx, item.GatewayID); svcErr != nil {
				return nil, svcErr
			}
			created, err := h.service.Create(ctx, item)
			if err != nil {
				return nil, err
			}
			return PresentCITrust(created), nil
		},
	}
	handlers.Handle(w, r, cfg, http.StatusCreated)
}

func (h *ciTrustHandler) Patch(w http.ResponseWriter, r *http.Request) {
	var patch CITrustPatchRequest
	cfg := &handlers.HandlerConfig{
		Body: &patch,
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			found, err := h.service.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			// Tenancy: the caller must manage the gateway the trust references
			// before any mutation, and before the body is judged, so a caller
			// who may not manage the trust learns nothing from a 400. gateway_id is not patchable, so the check on the
			// stored record covers the whole update (SEC-RBAC-22).
			if svcErr := h.authorizer.authorizeManageExisting(ctx, found.GatewayID); svcErr != nil {
				return nil, svcErr
			}
			// No REST value removes a stored event list: JSON null is refused
			// with 400 and nothing changes (PLAT-DATA-25).
			if patch.EventsNull {
				return nil, errors.Validation("subject.events: null is not allowed; send a list of event names, or omit the key to keep the stored list")
			}
			// Snapshot the derived find-by-name key from the pre-patch identity so
			// a patch that mutates a DeriveName input (role) re-derives the name,
			// keeping find-by-name resolving the new identity. A client-supplied
			// custom name (one that does not equal the pre-patch derived value) is
			// preserved, never clobbered (SDLC-CONF-13).
			oldDerivedName := DeriveName(found.CIProviderID, found.GatewayID, found.Role)
			// subject_repository and subject_project_path are updatable over gRPC
			// (the declarative-import path), so the human REST PATCH must accept them
			// too or a PATCH would silently drop them (FINDING 4). nil means
			// "unchanged", matching the sparse-PATCH semantics of the other fields.
			if patch.SubjectRepository != nil {
				found.SubjectRepository = patch.SubjectRepository
			}
			if patch.SubjectProjectPath != nil {
				found.SubjectProjectPath = patch.SubjectProjectPath
			}
			if patch.SubjectRef != nil {
				found.SubjectRef = patch.SubjectRef
			}
			if patch.SubjectEnvironment != nil {
				found.SubjectEnvironment = patch.SubjectEnvironment
			}
			if patch.SubjectRefProtected != nil {
				found.SubjectRefProtected = patch.SubjectRefProtected
			}
			if patch.SubjectWorkflowRef != nil {
				found.SubjectWorkflowRef = patch.SubjectWorkflowRef
			}
			// A list replaces the stored event list; an omitted key keeps it
			// (PLAT-DATA-25). JSON null was refused above.
			if patch.SubjectEvents != nil {
				found.SubjectEvents = patch.SubjectEvents
			}
			applyPatchSubject(found, patch.Subject)
			if patch.Role != nil {
				found.Role = *patch.Role
			}
			if found.Name == oldDerivedName {
				found.Name = DeriveName(found.CIProviderID, found.GatewayID, found.Role)
			}
			updated, err := h.service.Replace(ctx, found)
			if err != nil {
				return nil, err
			}
			return PresentCITrust(updated), nil
		},
	}
	handlers.Handle(w, r, cfg, http.StatusOK)
}

func (h *ciTrustHandler) Delete(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			found, err := h.service.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			// Tenancy: the caller must manage the gateway the trust references
			// before the trust is removed (SEC-RBAC-22).
			if svcErr := h.authorizer.authorizeManageExisting(ctx, found.GatewayID); svcErr != nil {
				return nil, svcErr
			}
			if err := h.service.Delete(ctx, id); err != nil {
				return nil, err
			}
			return nil, nil
		},
	}
	handlers.HandleDelete(w, r, cfg, http.StatusNoContent)
}

// applyPatchSubject applies the nested subject of a REST PATCH: a set key
// replaces the stored value, and an omitted key keeps it (PLAT-DATA-25).
func applyPatchSubject(found *CITrust, subject *CITrustPatchSubject) {
	if subject == nil {
		return
	}
	if subject.Repository != nil {
		found.SubjectRepository = subject.Repository
	}
	if subject.ProjectPath != nil {
		found.SubjectProjectPath = subject.ProjectPath
	}
	if subject.Ref != nil {
		found.SubjectRef = subject.Ref
	}
	if subject.Environment != nil {
		found.SubjectEnvironment = subject.Environment
	}
	if subject.RefProtected != nil {
		found.SubjectRefProtected = subject.RefProtected
	}
	if subject.WorkflowRef != nil {
		found.SubjectWorkflowRef = subject.WorkflowRef
	}
	if subject.Events != nil {
		found.SubjectEvents = subject.Events
	}
}

// ciTrustRoles are the roles a CITrust may grant, in the order of the CI
// trust options (PLAT-CITR-03, PLAT-CITR-27).
var ciTrustRoles = []string{"openshell-user", "openshell-admin"}

// Options serves the CI trust options of one gateway (PLAT-CITR-27). It makes
// no Keycloak and no Kubernetes call.
func (h *ciTrustHandler) Options(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			gatewayID := strings.TrimSpace(r.URL.Query().Get("gateway_id"))
			if gatewayID == "" {
				return nil, errors.Validation("gateway_id is required")
			}
			// The read rule of SEC-RBAC-22 decides first, so a caller who may
			// not read the gateway gets the same 404 as for an unknown gateway.
			canManage, svcErr := h.authorizer.authorizeOptions(ctx, gatewayID)
			if svcErr != nil {
				return nil, svcErr
			}
			opts, found, svcErr := h.service.Options(ctx, gatewayID)
			if svcErr != nil {
				return nil, svcErr
			}
			if !found {
				return nil, optionsNotFound()
			}
			return presentOptions(gatewayID, canManage, opts), nil
		},
	}
	handlers.HandleGet(w, r, cfg)
}

func presentOptions(gatewayID string, canManage bool, opts *Options) openapi.CITrustOptions {
	roles := []string{}
	if canManage {
		roles = append(roles, ciTrustRoles...)
	}
	providers := make([]openapi.CITrustOptionsProvider, 0, len(opts.Providers))
	for _, p := range opts.Providers {
		providers = append(providers, openapi.CITrustOptionsProvider{Id: p.ID, Name: p.Name, Forge: p.Forge, Ready: p.Ready})
	}
	total := opts.ProvidersTotal
	if total > math.MaxInt32 {
		total = math.MaxInt32
	}
	return openapi.CITrustOptions{
		GatewayId:       gatewayID,
		CanManage:       canManage,
		AllowedRoles:    roles,
		BrokerAvailable: opts.BrokerAvailable,
		Providers:       providers,
		ProvidersTotal:  int32(total),
	}
}
