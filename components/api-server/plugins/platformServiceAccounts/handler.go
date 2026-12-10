package platformServiceAccounts

import (
	"bytes"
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
	body, problem := readMutationBody(r)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	var request createRequest
	if err := decodeStrictJSONBytes(body, &request); err != nil {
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
		response.Items = append(response.Items, presentItemWithOwners(&items[i]))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *handler) Get(w http.ResponseWriter, r *http.Request) {
	account, problem := h.service.Get(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"])
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	writeJSON(w, http.StatusOK, presentGet(account, h.service.ConnectionFor(account)))
}

func (h *handler) Update(w http.ResponseWriter, r *http.Request) {
	body, problem := readMutationBody(r)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	var request updateRequest
	if err := decodeStrictJSONBytes(body, &request); err != nil {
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

func (h *handler) ListGateways(w http.ResponseWriter, r *http.Request) {
	options, problem := parseGatewayListOptions(r)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	page, problem := h.service.Gateways(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"], options)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	response := gatewayListResponse{
		Page: options.Page, Size: options.Size, Total: page.Total, HiddenCount: page.HiddenCount,
		Items: make([]gatewayResponse, 0, len(page.Items)),
	}
	for i := range page.Items {
		response.Items = append(response.Items, presentGateway(&page.Items[i]))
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

type addOwnerRequest struct {
	Username string `json:"username"`
}

// AddOwnerByUsername adds an owner named by a realm username (PLAT-PSA-22):
// 201 for a new owner, 200 when the user already was one.
func (h *handler) AddOwnerByUsername(w http.ResponseWriter, r *http.Request) {
	var request addOwnerRequest
	if err := decodeStrictJSON(r, &request); err != nil {
		writeProblem(w, validationProblem(invalidBody))
		return
	}
	owner, added, problem := h.service.AddOwnerByUsername(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"], request.Username)
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	status := http.StatusOK
	if added {
		status = http.StatusCreated
	}
	writeJSON(w, status, presentOwner(owner))
}

// SearchOwnerDirectory returns realm users who can be added as owners
// (PLAT-PSA-21).
func (h *handler) SearchOwnerDirectory(w http.ResponseWriter, r *http.Request) {
	candidates, problem := h.service.SearchOwnerDirectory(r.Context(), rbac.GetUserIDFromContext(r.Context()), mux.Vars(r)["id"], r.URL.Query().Get("search"))
	if problem != nil {
		writeProblem(w, problem)
		return
	}
	response := directoryResponse{Items: make([]directoryCandidateResponse, 0, len(candidates))}
	for _, candidate := range candidates {
		response.Items = append(response.Items, presentCandidate(candidate))
	}
	writeJSON(w, http.StatusOK, response)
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
	page, size, problem := parsePaging(query.Get("page"), query.Get("size"))
	if problem != nil {
		return ListOptions{}, problem
	}
	options := ListOptions{
		Page: page, Size: size, Sort: "created_at", Order: "desc",
		Status: query.Get("status"), Search: query.Get("search"), CostCenter: query.Get("cost_center"),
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

// parseGatewayListOptions reads the query of the account gateways list
// (PLAT-PSA-19).
func parseGatewayListOptions(r *http.Request) (GatewayListOptions, *APIError) {
	query := r.URL.Query()
	page, size, problem := parsePaging(query.Get("page"), query.Get("size"))
	if problem != nil {
		return GatewayListOptions{}, problem
	}
	options := GatewayListOptions{Page: page, Size: size}
	switch query.Get("sole_owner") {
	case "", "false":
	case "true":
		options.SoleOwner = true
	default:
		return GatewayListOptions{}, validationProblem("sole_owner must be true or false")
	}
	return options, nil
}

// parsePaging applies the shared page and size contract: page 1 or more
// (default 1), size 1 to 100 (default 20).
func parsePaging(pageValue, sizeValue string) (int, int, *APIError) {
	page, size := 1, 20
	var err error
	if pageValue != "" {
		page, err = strconv.Atoi(pageValue)
		if err != nil || page < 1 {
			return 0, 0, validationProblem("page must be an integer greater than zero")
		}
	}
	if sizeValue != "" {
		size, err = strconv.Atoi(sizeValue)
		if err != nil || size < 1 || size > 100 {
			return 0, 0, validationProblem("size must be between 1 and 100")
		}
	}
	return page, size, nil
}

// maxBodyBytes bounds every request body this handler reads.
const maxBodyBytes = 1 << 20

// readMutationBody reads the body of a REST create or PATCH and refuses it
// when it contains the federated_credentials key, with any value
// (PLAT-PSA-24). The route authorization lets every provisioned caller reach
// the handler, so this refusal comes after authentication and before the
// service authorizes the request, reads the account, or validates the rest
// of the body: its answer does not depend on the caller's rights or on
// whether the account exists. A body that is not a JSON object is left to
// the strict decoder.
func readMutationBody(r *http.Request) ([]byte, *APIError) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	if err != nil {
		return nil, validationProblem(invalidBody)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) == nil {
		if _, found := fields["federated_credentials"]; found {
			return nil, federatedCredentialsImportOnlyProblem()
		}
	}
	return body, nil
}

func decodeStrictJSONBytes(body []byte, target any) error {
	return decodeStrictJSONReader(bytes.NewReader(body), target)
}

func decodeStrictJSON(r *http.Request, target any) error {
	return decodeStrictJSONReader(io.LimitReader(r.Body, maxBodyBytes), target)
}

func decodeStrictJSONReader(reader io.Reader, target any) error {
	decoder := json.NewDecoder(reader)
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
	body := map[string]any{}
	for key, value := range problem.Fields {
		body[key] = value
	}
	body["code"] = problem.Code
	body["reason"] = problem.Message
	writeJSON(w, problem.Status, body)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
