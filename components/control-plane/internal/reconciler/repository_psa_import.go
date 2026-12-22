package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"unicode"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// PlatformServiceAccount import (platform-service-accounts.spec.md, PLAT-PSA-26,
// PLAT-PSA-27, PLAT-PSA-28). The RepositoryReconciler checks each declaration
// against the manifest shape, writes it through the API server's
// PlatformServiceAccountService as the control-plane import identity, and
// writes each refusal to the Repository status.

const (
	psaKind       = "PlatformServiceAccount"
	psaAPIVersion = "hypershell.redhat.io/v1"
	// psaErrorDomain is the ErrorInfo domain of an import refusal. It MUST stay
	// identical to api-server plugins/platformServiceAccounts ImportErrorDomain.
	psaErrorDomain = "hypershell.platform-service-accounts"

	psaReasonInvalidManifest       = "invalid_manifest"
	psaReasonInvalidContent        = "invalid_content"
	psaReasonNotDefaultBranchRoot  = "not_default_branch_root"
	psaReasonPruneRefused          = "prune_refused"
	psaReasonRepositoryNotVerified = "repository_not_verified"

	psaMaxOwners      = 20
	psaMaxCredentials = 20
	psaStatusDisabled = "disabled"
)

// psaCredentialNamePattern is the federated credential name rule (PLAT-PSA-24).
var psaCredentialNamePattern = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// PlatformServiceAccountWriter is the OPTIONAL ImportWriter capability that
// writes imported PlatformServiceAccounts over the PlatformServiceAccountService
// (PLAT-PSA-28). Every call carries the import ownership binding of repoID.
// Methods return the gRPC error unwrapped, so the reconciler can read the
// ErrorInfo reason of a refusal.
type PlatformServiceAccountWriter interface {
	ListOwnedPlatformServiceAccounts(ctx context.Context, repoID string) ([]*pb.PlatformServiceAccount, error)
	ListCIProviders(ctx context.Context) ([]*pb.CIProvider, error)
	CreatePlatformServiceAccount(ctx context.Context, repoID string, req *pb.CreatePlatformServiceAccountRequest) error
	UpdatePlatformServiceAccount(ctx context.Context, repoID string, req *pb.UpdatePlatformServiceAccountRequest) error
	DeletePlatformServiceAccount(ctx context.Context, repoID, id string) error
	DisablePlatformServiceAccount(ctx context.Context, repoID, id string) error
}

// ForgeDefaultBranchReader is the OPTIONAL SubtreeFetcher capability that reads
// the default branch the forge reports for a Repository (PLAT-PSA-27,
// refusal 7). A fetcher without it cannot prove the default branch, so every
// PlatformServiceAccount declaration it reads is refused.
type ForgeDefaultBranchReader interface {
	ForgeDefaultBranch(ctx context.Context, repo *pb.Repository, token string) (string, error)
}

// psaReport is one refusal written to the Repository status.
type psaReport struct {
	Name   string
	Reason string
	Detail string
}

// psaReasonImportError is the reason category of an import error: a failure of
// the PlatformServiceAccount phase that is not a refusal (PLAT-PSA-27, "Import
// errors"). It is not an ErrorInfo reason; the API server never returns it.
const psaReasonImportError = "import_error"

// Operations of an import error (PLAT-PSA-27, "Import errors"). The account
// operations name the PlatformServiceAccountService call that failed; the phase
// operations name a read that is not tied to one account.
const (
	psaOpCreate            = "create"
	psaOpUpdate            = "update"
	psaOpDelete            = "delete"
	psaOpDisable           = "disable"
	psaOpListOwnedAccounts = "list owned accounts"
	psaOpListCIProviders   = "list CI providers"
)

// psaImportError is one import error of a pass. Name is the account, or "" for
// a phase line. Message is already sanitized (sanitizeImportErrorMessage).
type psaImportError struct {
	Name      string
	Operation string
	Code      codes.Code
	Message   string
}

// detail renders `<operation> failed (<code>)`, followed by `: <message>` when
// the message is not empty.
func (e psaImportError) detail() string {
	d := fmt.Sprintf("%s failed (%s)", e.Operation, e.Code.String())
	if e.Message != "" {
		d += ": " + e.Message
	}
	return d
}

// newPSAImportError builds the import error of a failed operation from err: the
// canonical name of its gRPC code (Unknown when err carries no gRPC status) and
// its sanitized gRPC status message, not the chain of wrapped errors.
func newPSAImportError(name, operation string, err error) psaImportError {
	// status.Convert of a wrapped status error uses the whole chain as the
	// message, so take the innermost gRPC status directly.
	st := status.Convert(err)
	var withStatus interface{ GRPCStatus() *status.Status }
	if errors.As(err, &withStatus) {
		if inner := withStatus.GRPCStatus(); inner != nil {
			st = inner
		}
	}
	return psaImportError{
		Name:      name,
		Operation: operation,
		Code:      st.Code(),
		Message:   sanitizeImportErrorMessage(st.Message()),
	}
}

// formatPSAStatus renders the reports and import errors in the PLAT-PSA-27
// "Status format": the phase lines first, ordered by operation, then one line
// per account report or import error, `PlatformServiceAccount/<name>: <reason>:
// <detail>`, ordered by account name and then by reason, where import_error
// sorts with the reason codes. No line is the empty string.
func formatPSAStatus(reports []psaReport, importErrs []psaImportError) string {
	var phase []psaImportError
	accounts := append([]psaReport(nil), reports...)
	for _, ie := range importErrs {
		if ie.Name == "" {
			phase = append(phase, ie)
			continue
		}
		accounts = append(accounts, psaReport{Name: ie.Name, Reason: psaReasonImportError, Detail: ie.detail()})
	}
	sort.SliceStable(phase, func(i, j int) bool { return phase[i].Operation < phase[j].Operation })
	sort.SliceStable(accounts, func(i, j int) bool {
		if accounts[i].Name != accounts[j].Name {
			return accounts[i].Name < accounts[j].Name
		}
		return accounts[i].Reason < accounts[j].Reason
	})
	lines := make([]string, 0, len(phase)+len(accounts))
	for _, ie := range phase {
		lines = append(lines, fmt.Sprintf("%s: %s: %s", psaKind, psaReasonImportError, singleLine(ie.detail())))
	}
	for _, rep := range accounts {
		lines = append(lines, fmt.Sprintf("%s/%s: %s: %s", psaKind, singleLine(rep.Name), rep.Reason, singleLine(rep.Detail)))
	}
	return strings.Join(lines, "\n")
}

// singleLine collapses all whitespace runs, line breaks included, to one space
// and drops every other control character, so a repository-authored name or
// field cannot add a status line or a terminal escape sequence.
func singleLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// psaDeclaration is a manifest that passed the PLAT-PSA-26 shape check.
type psaDeclaration struct {
	Name        string
	Description *string
	CostCenter  *string
	Owners      []string
	Credentials []psaCredentialDeclaration
}

type psaCredentialDeclaration struct {
	Name     string
	Provider string
	Subject  map[string]interface{}
}

// manifestProblem is an invalid_manifest report detail.
type manifestProblem string

func (p manifestProblem) Error() string { return string(p) }

func manifestProblemf(format string, args ...any) error {
	return manifestProblem(fmt.Sprintf(format, args...))
}

// parsePSAManifest checks a rendered PlatformServiceAccount document against
// PLAT-PSA-26: only the defined fields, with their types, and the required
// spec.owners (1 to 20 distinct usernames) and spec.federated_credentials. A
// break is an error whose text is the invalid_manifest report detail.
func parsePSAManifest(name string, doc map[string]interface{}) (psaDeclaration, error) {
	decl := psaDeclaration{Name: name}
	if err := onlyKeys("", doc, "apiVersion", "kind", "metadata", "spec"); err != nil {
		return decl, err
	}
	if v, _ := doc["apiVersion"].(string); v != psaAPIVersion {
		return decl, manifestProblemf("apiVersion must be %s", psaAPIVersion)
	}
	meta, ok := doc["metadata"].(map[string]interface{})
	if !ok {
		return decl, manifestProblemf("metadata must be a mapping")
	}
	if err := onlyKeys("metadata.", meta, "name", "description"); err != nil {
		return decl, err
	}
	var err error
	if decl.Description, err = optionalString(meta, "description", "metadata.description"); err != nil {
		return decl, err
	}
	rawSpec, ok := doc["spec"]
	if !ok || rawSpec == nil {
		return decl, manifestProblemf("spec.owners is required")
	}
	spec, ok := rawSpec.(map[string]interface{})
	if !ok {
		return decl, manifestProblemf("spec must be a mapping")
	}
	if err := onlyKeys("spec.", spec, "owners", "cost_center", "federated_credentials"); err != nil {
		return decl, err
	}
	if decl.CostCenter, err = optionalString(spec, "cost_center", "spec.cost_center"); err != nil {
		return decl, err
	}
	if decl.Owners, err = parsePSAOwners(spec); err != nil {
		return decl, err
	}
	if decl.Credentials, err = parsePSACredentials(spec); err != nil {
		return decl, err
	}
	return decl, nil
}

func onlyKeys(prefix string, m map[string]interface{}, allowed ...string) error {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		found := false
		for _, a := range allowed {
			if key == a {
				found = true
				break
			}
		}
		if !found {
			return manifestProblemf("%s%s is not a field of a PlatformServiceAccount manifest", prefix, key)
		}
	}
	return nil
}

// optionalString reads an optional string field. An empty value is unset, as
// the API server stores it, so an unchanged declaration compares equal to the
// stored account and makes no write.
func optionalString(m map[string]interface{}, key, field string) (*string, error) {
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil, nil
	}
	v, ok := raw.(string)
	if !ok {
		return nil, manifestProblemf("%s must be a string", field)
	}
	if v == "" {
		return nil, nil
	}
	return &v, nil
}

func parsePSAOwners(spec map[string]interface{}) ([]string, error) {
	raw, ok := spec["owners"]
	if !ok || raw == nil {
		return nil, manifestProblemf("spec.owners is required")
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil, manifestProblemf("spec.owners must be a list of usernames")
	}
	if len(list) == 0 || len(list) > psaMaxOwners {
		return nil, manifestProblemf("spec.owners must list 1 to %d usernames", psaMaxOwners)
	}
	owners := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for i, item := range list {
		username, ok := item.(string)
		if !ok || strings.TrimSpace(username) == "" {
			return nil, manifestProblemf("spec.owners[%d] must be a non-empty username", i)
		}
		username = strings.TrimSpace(username)
		key := strings.ToLower(username)
		if _, dup := seen[key]; dup {
			return nil, manifestProblemf("spec.owners lists %q more than once", username)
		}
		seen[key] = struct{}{}
		owners = append(owners, username)
	}
	return owners, nil
}

func parsePSACredentials(spec map[string]interface{}) ([]psaCredentialDeclaration, error) {
	raw, ok := spec["federated_credentials"]
	if !ok || raw == nil {
		return nil, manifestProblemf("spec.federated_credentials is required")
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil, manifestProblemf("spec.federated_credentials must be a list")
	}
	out := make([]psaCredentialDeclaration, 0, len(list))
	for i, item := range list {
		field := fmt.Sprintf("spec.federated_credentials[%d]", i)
		m, ok := item.(map[string]interface{})
		if !ok {
			return nil, manifestProblemf("%s must be a mapping", field)
		}
		if err := onlyKeys(field+".", m, "name", "provider", "subject"); err != nil {
			return nil, err
		}
		name, ok := m["name"].(string)
		if !ok {
			return nil, manifestProblemf("%s.name is required", field)
		}
		provider, ok := m["provider"].(string)
		if !ok {
			return nil, manifestProblemf("%s.provider is required", field)
		}
		subject, ok := m["subject"].(map[string]interface{})
		if !ok {
			return nil, manifestProblemf("%s.subject must be a mapping", field)
		}
		out = append(out, psaCredentialDeclaration{Name: name, Provider: provider, Subject: subject})
	}
	return out, nil
}

// resolvePSACredentials applies the PLAT-PSA-24 content rules that need no API
// state beyond the CIProvider registry: 1 to 20 credentials, the name rule,
// distinct names, a provider that names a registered CIProvider, and a subject
// with exactly the keys of that provider's forge. A break is an error whose text
// is the invalid_content report detail. Self-trust and the forge match of the
// Repository are checked by the API server (PLAT-PSA-28).
func resolvePSACredentials(decl psaDeclaration, providers []*pb.CIProvider) ([]*pb.PlatformServiceAccountFederatedCredential, error) {
	if len(decl.Credentials) == 0 || len(decl.Credentials) > psaMaxCredentials {
		return nil, fmt.Errorf("spec.federated_credentials must list 1 to %d credentials", psaMaxCredentials)
	}
	byName := make(map[string]*pb.CIProvider, len(providers))
	for _, p := range providers {
		byName[p.GetName()] = p
	}
	seen := make(map[string]struct{}, len(decl.Credentials))
	out := make([]*pb.PlatformServiceAccountFederatedCredential, 0, len(decl.Credentials))
	for _, c := range decl.Credentials {
		if !psaCredentialNamePattern.MatchString(c.Name) {
			return nil, fmt.Errorf("credential %q: name must be 1 to 63 lowercase letters, digits, or '-', start with a letter, and not end with '-'", c.Name)
		}
		if _, dup := seen[c.Name]; dup {
			return nil, fmt.Errorf("credential %q is declared more than once", c.Name)
		}
		seen[c.Name] = struct{}{}
		provider, ok := byName[c.Provider]
		if !ok {
			return nil, fmt.Errorf("credential %q: provider %q is not a registered CIProvider", c.Name, c.Provider)
		}
		subject, err := psaSubject(c)
		if err != nil {
			return nil, err
		}
		if err := cisubject.Validate(provider.GetForge(), subject); err != nil {
			return nil, credentialSubjectError(c.Name, err)
		}
		var events *pb.CISubjectEvents
		if subject.Events != nil {
			events = &pb.CISubjectEvents{Names: append([]string(nil), *subject.Events...)}
		}
		out = append(out, &pb.PlatformServiceAccountFederatedCredential{
			Name:                c.Name,
			CiProviderId:        provider.GetMetadata().GetId(),
			SubjectRepository:   subject.Repository,
			SubjectProjectPath:  subject.ProjectPath,
			SubjectRef:          subject.Ref,
			SubjectEnvironment:  subject.Environment,
			SubjectWorkflowRef:  subject.WorkflowRef,
			SubjectRefProtected: subject.RefProtected,
			SubjectEvents:       events,
		})
	}
	return out, nil
}

// psaContentError is an invalid content report whose reason code is not
// invalid_content: field_not_supported_by_provider or event_not_allowed, the
// codes PLAT-PSA-24 names for a subject failure (PLAT-PSA-27 refusal 6).
type psaContentError struct {
	reason string
	detail string
}

func (e *psaContentError) Error() string { return e.detail }

// credentialSubjectError wraps a subject validation failure of the named
// credential. A failure with a PLAT-DATA-25 reason code keeps that code as the
// report reason, and the detail names the credential without repeating the code.
func credentialSubjectError(credential string, err error) error {
	var ve *cisubject.ValidationError
	if errors.As(err, &ve) && ve.Code != "" {
		detail := strings.TrimPrefix(ve.Error(), ve.Code+": ")
		return &psaContentError{reason: ve.Code, detail: fmt.Sprintf("credential %q: %s", credential, detail)}
	}
	return fmt.Errorf("credential %q: %w", credential, err)
}

// psaContentReason returns the report reason and detail of a failed content
// check: the code of a psaContentError, or invalid_content.
func psaContentReason(err error) (reason, detail string) {
	var ce *psaContentError
	if errors.As(err, &ce) {
		return ce.reason, ce.detail
	}
	return psaReasonInvalidContent, err.Error()
}

// psaSubject maps the declared subject keys to a cisubject.Subject. A key that
// no forge defines, or a value of the wrong type, is an error.
func psaSubject(c psaCredentialDeclaration) (cisubject.Subject, error) {
	var s cisubject.Subject
	keys := make([]string, 0, len(c.Subject))
	for key := range c.Subject {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		raw := c.Subject[key]
		if key == cisubject.KeyEvents {
			list, ok := raw.([]interface{})
			if !ok {
				return s, fmt.Errorf("credential %q: subject.%s must be a list of event names", c.Name, key)
			}
			events := make([]string, 0, len(list))
			for i, item := range list {
				name, ok := item.(string)
				if !ok {
					return s, fmt.Errorf("credential %q: subject.%s[%d] must be a string", c.Name, key, i)
				}
				events = append(events, name)
			}
			s.Events = &events
			continue
		}
		if key == cisubject.KeyRefProtected {
			v, ok := raw.(bool)
			if !ok {
				return s, fmt.Errorf("credential %q: subject.%s must be true or false", c.Name, key)
			}
			s.RefProtected = &v
			continue
		}
		var target **string
		switch key {
		case cisubject.KeyRepository:
			target = &s.Repository
		case cisubject.KeyProjectPath:
			target = &s.ProjectPath
		case cisubject.KeyRef:
			target = &s.Ref
		case cisubject.KeyEnvironment:
			target = &s.Environment
		case cisubject.KeyWorkflowRef:
			target = &s.WorkflowRef
		default:
			return s, fmt.Errorf("credential %q: subject.%s is not a defined subject key", c.Name, key)
		}
		v, ok := raw.(string)
		if !ok {
			return s, fmt.Errorf("credential %q: subject.%s must be a string", c.Name, key)
		}
		*target = &v
	}
	return s, nil
}

// psaRefusal returns the reason and message of an import refusal: a gRPC
// status that carries an ErrorInfo of psaErrorDomain (PLAT-PSA-28).
func psaRefusal(err error) (reason, message string, ok bool) {
	st, isStatus := status.FromError(err)
	if !isStatus || st == nil {
		return "", "", false
	}
	for _, detail := range st.Details() {
		info, isInfo := detail.(*errdetails.ErrorInfo)
		if isInfo && info.GetDomain() == psaErrorDomain && info.GetReason() != "" {
			reason, message := subjectRefusalReason(info.GetReason(), st.Message())
			return reason, message, true
		}
	}
	return "", "", false
}

// psaSubjectReasons are the subject validation codes of PLAT-DATA-25 that a
// refusal reports instead of invalid_content (PLAT-PSA-27 refusal 6).
var psaSubjectReasons = []string{cisubject.CodeFieldNotSupported, cisubject.CodeEventNotAllowed}

// subjectRefusalReason takes the subject validation code from an
// invalid_content refusal whose message carries it: a message that starts with
// the code, or that has it after a ": " separator, for example
// `platform service account "a": credential "c": event_not_allowed: ...`. The
// returned message drops the code so the status line names it once. Any other
// refusal is returned unchanged.
func subjectRefusalReason(reason, message string) (string, string) {
	for _, code := range psaSubjectReasons {
		if reason == code {
			return reason, stripReasonCode(message, code)
		}
	}
	if reason != psaReasonInvalidContent {
		return reason, message
	}
	for _, code := range psaSubjectReasons {
		if strings.HasPrefix(message, code) || strings.Contains(message, ": "+code+":") {
			return code, stripReasonCode(message, code)
		}
	}
	return reason, message
}

// stripReasonCode removes the first `<code>: ` (or a bare leading code) from
// message.
func stripReasonCode(message, code string) string {
	if strings.HasPrefix(message, code) {
		return strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(message, code), ":"), " ")
	}
	return strings.Replace(message, ": "+code+": ", ": ", 1)
}

// normalizeImportPath strips a leading `./` and leading and trailing `/` as
// PLAT-PSA-27 refusal 7 defines.
func normalizeImportPath(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	for strings.HasPrefix(p, "./") {
		p = strings.Trim(strings.TrimPrefix(p, "./"), "/")
	}
	return p
}

// forgeDefaultLookup reads the forge default branch of one Repository at most
// once per pass.
type forgeDefaultLookup struct {
	reader ForgeDefaultBranchReader
	repo   *pb.Repository
	token  string
	done   bool
	branch string
	err    error
	// rootOfForgeDefault reports that the import reads the `.hypershell` root
	// of the forge default branch (the import_source verified_commit), so
	// refusal 7 cannot hold.
	rootOfForgeDefault bool
}

func newForgeDefaultLookup(fetcher SubtreeFetcher, repo *pb.Repository, token string) *forgeDefaultLookup {
	reader, _ := fetcher.(ForgeDefaultBranchReader)
	return &forgeDefaultLookup{reader: reader, repo: repo, token: token}
}

func (l *forgeDefaultLookup) get(ctx context.Context) (string, error) {
	if l.done {
		return l.branch, l.err
	}
	l.done = true
	if l.reader == nil {
		l.err = errors.New("the repository fetcher cannot read the forge default branch")
		return "", l.err
	}
	l.branch, l.err = l.reader.ForgeDefaultBranch(ctx, l.repo, l.token)
	return l.branch, l.err
}

// defaultBranchRootProblem returns the not_default_branch_root detail when the
// content the import reads is not the `.hypershell` root of the forge default
// branch (PLAT-PSA-27, refusal 7), or "" when it is.
func defaultBranchRootProblem(ctx context.Context, repo *pb.Repository, forge *forgeDefaultLookup) string {
	if forge.rootOfForgeDefault {
		return ""
	}
	branch := repo.GetDefaultBranch()
	if branch == "" {
		branch = defaultBranch
	}
	path := normalizeImportPath(repo.GetImportPath())
	readPath := path
	if readPath == "" {
		readPath = defaultImportPath
	}
	forgeBranch, err := forge.get(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Repository import: forge default branch could not be read",
			"name", repo.GetName(),
			"repository_id", repo.GetMetadata().GetId(),
			"error", err)
		return fmt.Sprintf("the import read branch %q at path %q, and the forge default branch could not be read", branch, readPath)
	}
	if branch != forgeBranch || (path != "" && path != defaultImportPath) {
		return fmt.Sprintf("the import read branch %q at path %q, but only the %q root of the forge default branch %q may declare a platform service account",
			branch, readPath, defaultImportPath, forgeBranch)
	}
	return ""
}

// psaPassResult is the outcome of the PlatformServiceAccount phase of a pass.
type psaPassResult struct {
	reports []psaReport
	// importErrs are the failures of the phase that are not refusals
	// (PLAT-PSA-27, "Import errors").
	importErrs []psaImportError
	// relevant reports that the Repository owns an imported account or declares
	// one, so later passes read the forge default branch (PLAT-PSA-27).
	relevant bool
	// forgeBranch is the forge default branch read in this pass, "" when it was
	// not read or the read failed.
	forgeBranch string
}

// importPlatformServiceAccounts runs the PlatformServiceAccount phase of a pass:
// refusal 7, the manifest check, create and update of each declaration, and
// prune of each owned account that is no longer declared (PLAT-PSA-27). A
// refusal becomes a report; any other failure is an import error.
func (r *RepositoryReconciler) importPlatformServiceAccounts(ctx context.Context, repo *pb.Repository, docs []RenderedResource, forge *forgeDefaultLookup) psaPassResult {
	var res psaPassResult
	repoID := repo.GetMetadata().GetId()
	w, ok := r.writer.(PlatformServiceAccountWriter)
	if !ok {
		if len(docs) > 0 {
			// A control-plane failure before the first call: it stops the list
			// of owned accounts, so it is that operation's phase line, with the
			// code Unknown (PLAT-PSA-27, "Import errors").
			res.importErrs = append(res.importErrs, psaImportError{
				Operation: psaOpListOwnedAccounts,
				Code:      codes.Unknown,
				Message:   fmt.Sprintf("the import writer cannot write %s", psaKind),
			})
		}
		return res
	}
	owned, err := w.ListOwnedPlatformServiceAccounts(ctx, repoID)
	if err != nil {
		// No account is created, changed, pruned, or disabled, and the phase
		// line is the only line (PLAT-PSA-27, "Import errors").
		res.relevant = len(docs) > 0
		res.importErrs = append(res.importErrs, newPSAImportError("", psaOpListOwnedAccounts, err))
		return res
	}
	res.relevant = len(docs) > 0 || len(owned) > 0
	if !res.relevant {
		return res
	}

	// Refusal 7: while it holds, no account of this Repository is created,
	// changed, pruned, or disabled.
	problem := defaultBranchRootProblem(ctx, repo, forge)
	if branch, err := forge.get(ctx); err == nil {
		res.forgeBranch = branch
	}
	if problem != "" {
		for _, doc := range docs {
			res.reports = append(res.reports, psaReport{Name: doc.Name, Reason: psaReasonNotDefaultBranchRoot, Detail: problem})
		}
		return res
	}

	ownedByName := make(map[string]*pb.PlatformServiceAccount, len(owned))
	for _, account := range owned {
		ownedByName[account.GetName()] = account
	}
	declared := make(map[string]struct{}, len(docs))
	var providers []*pb.CIProvider
	providersLoaded := false
	providersFailed := false

	for _, doc := range docs {
		declared[doc.Name] = struct{}{}
		decl, err := parsePSAManifest(doc.Name, doc.Doc)
		if err != nil {
			res.reports = append(res.reports, psaReport{Name: doc.Name, Reason: psaReasonInvalidManifest, Detail: err.Error()})
			continue
		}
		if providersFailed {
			// One phase line for the failed registry read, also when it stops
			// more than one declaration (PLAT-PSA-27, "Import errors").
			continue
		}
		if !providersLoaded {
			providers, err = w.ListCIProviders(ctx)
			if err != nil {
				providersFailed = true
				res.importErrs = append(res.importErrs, newPSAImportError("", psaOpListCIProviders, err))
				continue
			}
			providersLoaded = true
		}
		credentials, err := resolvePSACredentials(decl, providers)
		if err != nil {
			reason, detail := psaContentReason(err)
			res.reports = append(res.reports, psaReport{Name: doc.Name, Reason: reason, Detail: detail})
			continue
		}
		existing, exists := ownedByName[decl.Name]
		operation := psaOpCreate
		if exists {
			// The account is also updated when only its declaring file moved
			// (PLAT-DATA-11, "Source path").
			if psaMatchesDeclaration(existing, decl, credentials) && sourcePathUnchanged(existing.SourcePath, doc) {
				continue
			}
			operation = psaOpUpdate
			err = w.UpdatePlatformServiceAccount(ctx, repoID, &pb.UpdatePlatformServiceAccountRequest{
				Id: existing.GetId(), Description: decl.Description, CostCenter: decl.CostCenter,
				Owners: decl.Owners, FederatedCredentials: credentials, SourcePath: sourcePathOf(doc),
			})
		} else {
			err = w.CreatePlatformServiceAccount(ctx, repoID, &pb.CreatePlatformServiceAccountRequest{
				Name: decl.Name, Description: decl.Description, CostCenter: decl.CostCenter,
				Owners: decl.Owners, FederatedCredentials: credentials, SourcePath: sourcePathOf(doc),
			})
		}
		if err != nil {
			res.collect(decl.Name, operation, err)
		}
	}

	names := make([]string, 0, len(ownedByName))
	for name := range ownedByName {
		if _, keep := declared[name]; !keep {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		account := ownedByName[name]
		err := w.DeletePlatformServiceAccount(ctx, repoID, account.GetId())
		if err == nil {
			slog.InfoContext(ctx, "Repository import: pruned owned resource", "kind", psaKind, "name", name, "repository_id", repoID)
			continue
		}
		if status.Code(err) == codes.NotFound {
			continue
		}
		if reason, _, refused := psaRefusal(err); refused && reason == psaReasonPruneRefused {
			// A refused prune stops CI from acting as the account; an account
			// that is already disabled, or whose disable is recorded and still
			// converging, is not disabled again (PLAT-PSA-27, Prune).
			if account.GetStatus() != psaStatusDisabled && account.GetDisabledAt() == nil {
				if derr := w.DisablePlatformServiceAccount(ctx, repoID, account.GetId()); derr != nil {
					res.collect(name, psaOpDisable, derr)
				}
			}
		}
		res.collect(name, psaOpDelete, err)
	}
	return res
}

// collect records err of the named account's operation as a report when it is
// an import refusal and as an import error otherwise.
func (res *psaPassResult) collect(name, operation string, err error) {
	if reason, message, ok := psaRefusal(err); ok {
		res.reports = append(res.reports, psaReport{Name: name, Reason: reason, Detail: message})
		return
	}
	res.importErrs = append(res.importErrs, newPSAImportError(name, operation, err))
}

// logImportErrors logs each import error of the pass once, with repository_id,
// the account name (none for a phase line), the operation, the gRPC code, and
// the sanitized message, so the log holds no secret (PLAT-PSA-27, "Logs";
// SEC-STD-01).
func logImportErrors(ctx context.Context, repoID string, importErrs []psaImportError) {
	for _, ie := range importErrs {
		attrs := []any{"repository_id", repoID}
		if ie.Name != "" {
			attrs = append(attrs, "name", ie.Name)
		}
		attrs = append(attrs, "operation", ie.Operation, "code", ie.Code.String(), "message", ie.Message)
		slog.WarnContext(ctx, "Repository import: PlatformServiceAccount import error", attrs...)
	}
}

// psaMatchesDeclaration reports whether the stored account already has the
// declared fields, owners, and credentials, so an unchanged declaration makes
// no write. It mirrors the API server's own comparison: optional strings are
// compared as set or unset, owners ignore order and ASCII case, and credentials
// are matched by name.
func psaMatchesDeclaration(account *pb.PlatformServiceAccount, decl psaDeclaration, credentials []*pb.PlatformServiceAccountFederatedCredential) bool {
	if !stringPtrEqual(account.Description, decl.Description) || !stringPtrEqual(account.CostCenter, decl.CostCenter) {
		return false
	}
	if !sameUsernames(account.GetOwners(), decl.Owners) {
		return false
	}
	stored := account.GetFederatedCredentials()
	if len(stored) != len(credentials) {
		return false
	}
	byName := make(map[string]*pb.PlatformServiceAccountFederatedCredential, len(stored))
	for _, c := range stored {
		byName[c.GetName()] = c
	}
	for _, want := range credentials {
		have, ok := byName[want.GetName()]
		if !ok || have.GetCiProviderId() != want.GetCiProviderId() ||
			!stringPtrEqual(have.SubjectRepository, want.SubjectRepository) ||
			!stringPtrEqual(have.SubjectProjectPath, want.SubjectProjectPath) ||
			!stringPtrEqual(have.SubjectRef, want.SubjectRef) ||
			!stringPtrEqual(have.SubjectEnvironment, want.SubjectEnvironment) ||
			!stringPtrEqual(have.SubjectWorkflowRef, want.SubjectWorkflowRef) ||
			!boolPtrEqual(have.SubjectRefProtected, want.SubjectRefProtected) ||
			!subjectEventsEqual(have.GetSubjectEvents(), want.GetSubjectEvents()) {
			return false
		}
	}
	return true
}

func sameUsernames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	norm := func(in []string) []string {
		out := make([]string, 0, len(in))
		for _, s := range in {
			out = append(out, strings.ToLower(strings.TrimSpace(s)))
		}
		sort.Strings(out)
		return out
	}
	x, y := norm(a), norm(b)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// splitPSA separates the PlatformServiceAccount declarations, which the PSA
// phase writes, from the ext resources that UpsertAll writes and prunes.
func splitPSA(desired []RenderedResource) (ext, psas []RenderedResource) {
	for _, res := range desired {
		if res.Kind == psaKind {
			psas = append(psas, res)
			continue
		}
		ext = append(ext, res)
	}
	return ext, psas
}

// ListOwnedPlatformServiceAccounts pages through the accounts the Repository
// imported. The API server scopes the list to the Repository of the import
// binding (PLAT-PSA-28).
func (w *grpcImportWriter) ListOwnedPlatformServiceAccounts(ctx context.Context, repoID string) ([]*pb.PlatformServiceAccount, error) {
	octx := withOwnership(ctx, repoID)
	var out []*pb.PlatformServiceAccount
	for page := int32(1); ; page++ {
		resp, err := w.psas.ListPlatformServiceAccounts(octx, &pb.ListPlatformServiceAccountsRequest{Page: page, Size: w.pageSize})
		if err != nil {
			return nil, err
		}
		items := resp.GetItems()
		for _, item := range items {
			// Defense in depth: never write an account another Repository owns.
			if item.GetRepositoryId() == repoID {
				out = append(out, item)
			}
		}
		if int32(len(items)) < w.pageSize {
			return out, nil
		}
	}
}

// ListCIProviders lists the platform-wide CIProvider registry that a federated
// credential's provider name resolves against.
func (w *grpcImportWriter) ListCIProviders(ctx context.Context) ([]*pb.CIProvider, error) {
	return w.listCIProviders(ctx)
}

func (w *grpcImportWriter) CreatePlatformServiceAccount(ctx context.Context, repoID string, req *pb.CreatePlatformServiceAccountRequest) error {
	_, err := w.psas.CreatePlatformServiceAccount(withImportWrite(ctx, repoID), req)
	return err
}

func (w *grpcImportWriter) UpdatePlatformServiceAccount(ctx context.Context, repoID string, req *pb.UpdatePlatformServiceAccountRequest) error {
	_, err := w.psas.UpdatePlatformServiceAccount(withImportWrite(ctx, repoID), req)
	return err
}

func (w *grpcImportWriter) DeletePlatformServiceAccount(ctx context.Context, repoID, id string) error {
	_, err := w.psas.DeletePlatformServiceAccount(withOwnership(ctx, repoID), &pb.DeletePlatformServiceAccountRequest{Id: id})
	return err
}

func (w *grpcImportWriter) DisablePlatformServiceAccount(ctx context.Context, repoID, id string) error {
	_, err := w.psas.DisablePlatformServiceAccount(withOwnership(ctx, repoID), &pb.DisablePlatformServiceAccountRequest{Id: id})
	return err
}
