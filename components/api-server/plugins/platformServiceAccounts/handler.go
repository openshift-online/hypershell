package platformServiceAccounts

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

type handler struct{ service Service }

func NewHandler(service Service) *handler { return &handler{service: service} }

type createRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	CostCenter  *string `json:"cost_center"`
}

type updateRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	CostCenter  *string `json:"cost_center"`
}

const invalidBody = "The request body is not valid JSON or contains an unknown field"

func (h *handler) Create(w http.ResponseWriter, r *http.Request) {
	var request createRequest
	if err := decodeStrictJSON(r, &request); err != nil {
		writeProblem(w, validationProblem(invalidBody))
		return
	}
	input := CreateInput{Name: request.Name, Description: emptyToNil(request.Description), CostCenter: emptyToNil(request.CostCenter)}
	result, problem := h.service.Create(r.Context(), rbac.GetUserIDFromContext(r.Context()), input)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	writeSecret(w, http.StatusCreated, result)
}

func (h *handler) List(w http.ResponseWriter, r *http.Request) {
	options, problem := parseListOptions(r)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	items, total, problem := h.service.List(r.Context(), rbac.GetUserIDFromContext(r.Context()), options)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	response := listResponse{Page: options.Page, Size: options.Size, Total: total, Items: make([]itemResponse, 0, len(items))}
	for i := range items {
		response.Items = append(response.Items, presentItem(&items[i]))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *handler) Get(w http.ResponseWriter, r *http.Request) {
	account, problem := h.service.Get(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"])
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	writeJSON(w, http.StatusOK, getResponse{itemResponse: presentItem(account), Connection: h.service.ConnectionFor(account)})
}

func (h *handler) Update(w http.ResponseWriter, r *http.Request) {
	var request updateRequest
	if err := decodeStrictJSON(r, &request); err != nil {
		writeProblem(w, validationProblem(invalidBody))
		return
	}
	account, problem := h.service.Update(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"], UpdateInput(request))
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	writeJSON(w, http.StatusOK, presentItem(account))
}

func (h *handler) RegenerateSecret(w http.ResponseWriter, r *http.Request) {
	result, problem := h.service.RegenerateSecret(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"])
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	writeSecret(w, http.StatusOK, result)
}

func (h *handler) Disable(w http.ResponseWriter, r *http.Request) { h.setEnabled(w, r, false) }

func (h *handler) Enable(w http.ResponseWriter, r *http.Request) { h.setEnabled(w, r, true) }

func (h *handler) setEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	account, complete, problem := h.service.SetEnabled(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"], enabled)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	status := http.StatusAccepted
	if complete {
		status = http.StatusOK
	}
	writeJSON(w, status, presentItem(account))
}

func (h *handler) Delete(w http.ResponseWriter, r *http.Request) {
	account, complete, problem := h.service.Delete(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"])
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	if complete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusAccepted, presentItem(account))
}

func (h *handler) ListOwners(w http.ResponseWriter, r *http.Request) {
	owners, problem := h.service.Owners(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"])
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	response := ownerListResponse{Items: make([]ownerResponse, 0, len(owners))}
	for i := range owners {
		response.Items = append(response.Items, presentOwner(&owners[i]))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *handler) AddOwner(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	owner, problem := h.service.AddOwner(r.Context(), rbac.GetUserIDFromContext(r.Context()), vars["id"], vars["user_id"])
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	writeJSON(w, http.StatusOK, presentOwner(owner))
}

func (h *handler) RemoveOwner(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	if problem := h.service.RemoveOwner(r.Context(), rbac.GetUserIDFromContext(r.Context()), vars["id"], vars["user_id"]); problem != nil {
		writeProblem(w, problem)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseListOptions(r *http.Request) (ListOptions, *APIError) {
	query := r.URL.Query()
	options := ListOptions{
		Page: 1, Size: 20, Sort: "created_at", Order: "desc",
		Status: query.Get("status"), Search: query.Get("search"), CostCenter: query.Get("cost_center"),
	}
	var err error
	if value := query.Get("page"); value != "" {
		options.Page, err = strconv.Atoi(value)
		if err != nil || options.Page < 1 {
			return ListOptions{}, validationProblem("page must be an integer greater than zero")
		}
	}
	if value := query.Get("size"); value != "" {
		options.Size, err = strconv.Atoi(value)
		if err != nil || options.Size < 1 || options.Size > 100 {
			return ListOptions{}, validationProblem("size must be between 1 and 100")
		}
	}
	if value := query.Get("sort"); value != "" {
		options.Sort = value
	}
	if value := query.Get("order"); value != "" {
		options.Order = value
	}
	validStatus := map[string]bool{"": true, StatusProvisioning: true, StatusReady: true, StatusDegraded: true, StatusDisabled: true, StatusDeleting: true, StatusError: true}
	validSort := map[string]bool{"name": true, "status": true, "created_at": true}
	if !validStatus[options.Status] {
		return ListOptions{}, validationProblem("status is not valid")
	}
	if !validSort[options.Sort] {
		return ListOptions{}, validationProblem("sort is not valid")
	}
	if options.Order != "asc" && options.Order != "desc" {
		return ListOptions{}, validationProblem("order must be asc or desc")
	}
	return options, nil
}

func decodeStrictJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("multiple JSON values")
	}
	return nil
}

// writeSecret writes the only responses that carry a client secret. They must
// never be cached (PLAT-PSA-03).
func writeSecret(w http.ResponseWriter, status int, result *SecretResult) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, status, secretResponse{itemResponse: presentItem(result.Account), Credential: result.Credential})
}

func writeProblem(w http.ResponseWriter, problem *APIError) {
	writeJSON(w, problem.Status, map[string]string{"code": problem.Code, "reason": problem.Message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
