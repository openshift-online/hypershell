package repositories

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/handlers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type repositoryHandler struct {
	service RepositoryService
	generic services.GenericService
	access  *accessResolver
}

func NewRepositoryHandler(service RepositoryService, generic services.GenericService, access *accessResolver) *repositoryHandler {
	return &repositoryHandler{service: service, generic: generic, access: access}
}

// publicReasonPrefixes are the reasons of 429 and 503 errors that the
// repository handlers send as is. The framework hides the reason of a 5xx
// error, but these reasons hold no internal detail and clients act on them
// (PLAT-DATA-37, PLAT-DATA-38, PLAT-DATA-43, PLAT-DATA-46).
var publicReasonPrefixes = []string{
	forgeUnavailableReasonPrefix,
	verificationUnavailableReasonPrefix,
	pendingLimitReasonPrefix,
	verifyRateLimitedReasonPrefix,
	deleteIncompleteReasonPrefix,
}

// writeServiceError is the error handler of the repository routes.
func writeServiceError(ctx context.Context, w http.ResponseWriter, err *errors.ServiceError) {
	for _, prefix := range publicReasonPrefixes {
		if strings.HasPrefix(err.Reason, prefix) {
			body := err.AsOpenapiError(logger.GetOperationID(ctx))
			body.Reason = openapi.PtrString(err.Reason)
			writeJSON(w, err.HttpCode, body)
			return
		}
	}
	handlers.HandleError(ctx, w, err)
}

func writeJSON(w http.ResponseWriter, code int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Vary", "Authorization")
	w.WriteHeader(code)
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return
		}
		_, _ = w.Write(raw)
	}
}

// present renders r for the caller of ctx.
func (h *repositoryHandler) present(ctx context.Context, r *Repository) (openapi.Repository, *errors.ServiceError) {
	c, svcErr := h.access.resolve(ctx)
	if svcErr != nil {
		return openapi.Repository{}, svcErr
	}
	return h.presentAs(ctx, c, r)
}

// presentAs renders r for the resolved caller c.
func (h *repositoryHandler) presentAs(ctx context.Context, c caller, r *Repository) (openapi.Repository, *errors.ServiceError) {
	statuses, vc, svcErr := h.service.Statuses(ctx)
	if svcErr != nil {
		return openapi.Repository{}, svcErr
	}
	return PresentRepository(r, viewOf(r, statuses, vc), c.seesChallenge(r)), nil
}

func (h *repositoryHandler) List(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		ErrorHandler: writeServiceError,
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			c, svcErr := h.access.resolve(ctx)
			if svcErr != nil {
				return nil, svcErr
			}
			listArgs := services.NewListArguments(r.URL.Query())
			if svcErr := h.restrictToVisible(ctx, c, listArgs); svcErr != nil {
				return nil, svcErr
			}
			var items []Repository
			paging, err := h.generic.List(ctx, "id", listArgs, &items)
			if err != nil {
				return nil, err
			}
			statuses, vc, svcErr := h.service.Statuses(ctx)
			if svcErr != nil {
				return nil, svcErr
			}
			kindStr := "RepositoryList"
			pageVal := int32(paging.Page)
			sizeVal := int32(paging.Size)
			totalVal := int32(paging.Total)
			list := openapi.RepositoryList{
				Kind:  &kindStr,
				Page:  &pageVal,
				Size:  &sizeVal,
				Total: &totalVal,
				Items: []openapi.Repository{},
			}
			for i := range items {
				item := &items[i]
				list.Items = append(list.Items, PresentRepository(item, viewOf(item, statuses, vc), c.seesChallenge(item)))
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

func (h *repositoryHandler) Get(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		ErrorHandler: writeServiceError,
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			c, svcErr := h.access.resolve(ctx)
			if svcErr != nil {
				return nil, svcErr
			}
			item, err := h.service.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			if !c.sees(item) {
				// The same 404 as for an id that names no Repository, so
				// the response does not tell that the registration exists
				// (PLAT-DATA-41, SEC-RBAC-10).
				return nil, notFound(id)
			}
			out, svcErr := h.presentAs(ctx, c, item)
			if svcErr != nil {
				return nil, svcErr
			}
			// What a delete removes: only for a caller who may delete the
			// registration (PLAT-DATA-46, "Visibility of what a delete
			// removes"), and only in the get by ID.
			// A failed impact read omits the field and does not fail the
			// get: the client then treats the impact as unknown and takes
			// the safer typed confirmation (WEB-REPO-15, "Impact unknown").
			if c.canDelete(item) {
				impact, svcErr := h.service.DeleteImpact(ctx, item.ID)
				if svcErr != nil {
					slog.ErrorContext(ctx, "repository get: reading what a delete removes failed; imported_resources omitted",
						"repository_id", item.ID, "error", svcErr.Error())
				} else {
					out.ImportedResources = PresentImportedResources(impact, item.Name)
				}
			}
			return out, nil
		},
	}
	handlers.HandleGet(w, r, cfg)
}

// notFound is the error of a get of a Repository id that does not exist.
func notFound(id string) *errors.ServiceError {
	return services.HandleGetError("Repository", "id", id, gorm.ErrRecordNotFound)
}

// restrictToVisible limits a list of a caller without platform:admin to the
// registrations that are visible to the caller (PLAT-DATA-41, "Visible
// registrations"). The restriction is part of the search, so the database
// query applies it before it counts, sorts, and pages: total, page, size,
// search, and orderBy act only on the visible rows. The caller's search is
// checked on its own first, so it cannot widen the restriction
// (SEC-RBAC-10).
func (h *repositoryHandler) restrictToVisible(ctx context.Context, c caller, listArgs *services.ListArguments) *errors.ServiceError {
	if c.admin {
		return nil
	}
	if svcErr := extsearch.ValidateKindSearch(listArgs.Search, &Repository{}); svcErr != nil {
		return svcErr
	}
	ids, svcErr := h.service.VisibleIDs(ctx, c.username)
	if svcErr != nil {
		return svcErr
	}
	filter := visibleIDsFilter(ids)
	if strings.TrimSpace(listArgs.Search) == "" {
		listArgs.Search = filter
	} else {
		listArgs.Search = "(" + listArgs.Search + ") and " + filter
	}
	return nil
}

// visibleIDsFilter is the search clause that selects the Repositories ids.
// With no id it selects nothing: no Repository has an empty id, and the
// query still runs, so the list keeps its paging fields and its search and
// orderBy checks.
func visibleIDsFilter(ids []string) string {
	if len(ids) == 0 {
		return "id in ('')"
	}
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = "'" + strings.ReplaceAll(id, "'", "''") + "'"
	}
	return "id in (" + strings.Join(quoted, ", ") + ")"
}

func (h *repositoryHandler) Create(w http.ResponseWriter, r *http.Request) {
	var resource openapi.Repository
	cfg := &handlers.HandlerConfig{
		Body:         &resource,
		ErrorHandler: writeServiceError,
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			if _, svcErr := h.access.resolve(ctx); svcErr != nil {
				return nil, svcErr
			}
			item := ConvertRepository(resource)
			created, err := h.service.Create(ctx, item)
			if err != nil {
				return nil, err
			}
			return h.present(ctx, created)
		},
	}
	handlers.Handle(w, r, cfg, http.StatusCreated)
}

// authorize loads Repository id and checks the caller against allowed. A
// caller that allowed refuses gets 403 Forbidden with the reason deny.
func (h *repositoryHandler) authorize(ctx context.Context, id string, allowed func(caller, *Repository) bool, deny string) (*Repository, *errors.ServiceError) {
	c, svcErr := h.access.resolve(ctx)
	if svcErr != nil {
		return nil, svcErr
	}
	found, svcErr := h.service.Get(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	if !allowed(c, found) {
		return nil, errors.Forbidden("%s", deny)
	}
	return found, nil
}

const (
	denyPatch  = "updating this repository registration requires being an owner of the registration or platform:admin"
	denyVerify = "requesting verification requires being an owner or the registrant of the registration, or platform:admin"
	denyDelete = "deleting this repository registration requires being an owner, its registrant while it has no owners, or platform:admin"
)

func (h *repositoryHandler) Patch(w http.ResponseWriter, r *http.Request) {
	var patch RepositoryPatchRequest
	cfg := &handlers.HandlerConfig{
		Body:         &patch,
		ErrorHandler: writeServiceError,
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			if _, svcErr := h.authorize(ctx, id, caller.canPatch, denyPatch); svcErr != nil {
				return nil, svcErr
			}
			updated, err := h.service.Patch(ctx, id, patch)
			if err != nil {
				return nil, err
			}
			return h.present(ctx, updated)
		},
	}
	handlers.Handle(w, r, cfg, http.StatusOK)
}

// Verify is the verification request of PLAT-DATA-43. The body is empty or
// an empty JSON object.
func (h *repositoryHandler) Verify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		writeServiceError(ctx, w, errors.MalformedRequest("Unable to read request body: %s", err))
		return
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 {
		var body map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &body); err != nil || len(body) > 0 {
			writeServiceError(ctx, w, errors.Validation("the verification request body must be empty or {}"))
			return
		}
	}
	id := mux.Vars(r)["id"]
	if _, svcErr := h.authorize(ctx, id, caller.canRequestVerification, denyVerify); svcErr != nil {
		writeServiceError(ctx, w, svcErr)
		return
	}
	item, retryAfter, svcErr := h.service.RequestVerification(ctx, id)
	if svcErr != nil {
		if retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		}
		writeServiceError(ctx, w, svcErr)
		return
	}
	out, svcErr := h.present(ctx, item)
	if svcErr != nil {
		writeServiceError(ctx, w, svcErr)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}

func (h *repositoryHandler) Delete(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		ErrorHandler: writeServiceError,
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			c, svcErr := h.access.resolve(ctx)
			if svcErr != nil {
				return nil, svcErr
			}
			// Check the caller before the delete takes its lock, and again
			// against the Repository as read under the lock, so a change of
			// owners that commits in between is honored.
			check := func(found *Repository) *errors.ServiceError {
				if !c.canDelete(found) {
					return errors.Forbidden("%s", denyDelete)
				}
				return nil
			}
			found, svcErr := h.service.Get(ctx, id)
			if svcErr != nil {
				return nil, svcErr
			}
			if svcErr := check(found); svcErr != nil {
				return nil, svcErr
			}
			if err := h.service.DeleteAs(ctx, id, check); err != nil {
				return nil, err
			}
			return nil, nil
		},
	}
	handlers.HandleDelete(w, r, cfg, http.StatusNoContent)
}
