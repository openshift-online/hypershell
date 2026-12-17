package rbac

import (
	"context"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// Declarative-import write binding (rbac-enforcement.spec.md "gRPC Authorization",
// "Declarative-import writes"; control-plane.spec.md "Declarative `.hypershell`
// Import Reconciliation"). The control-plane import reconciler is the single bounded
// path by which the control plane writes HyperShell API desired state. Its gRPC
// writes to the owned import ext kinds are authorized only when ALL of the following
// hold:
//
//  1. the caller is a registered control-plane identity (its JWT subject resolves to
//     a ManagedCluster) - NOT merely a bootstrap-service-account allowlist entry;
//  2. the write carries the reconciled Repository's id in trusted gRPC metadata
//     (ImportRepositoryMetadataKey), distinct from any repository_id field in the
//     request body; and
//  3. the server validates that named Repository exists (it is a real, registered
//     Repository, via ImportRepositoryResolver).
//
// This is the concrete, server-validated mechanism that binds a write to "the
// reconciled Repository": authority derives from the control-plane identity AND a
// real named Repository, so a caller cannot forge ownership. The ownership mark on
// the written resource is then set server-side from this metadata (never from the
// request body) and cross-Repository writes are refused in the handlers
// (EnforceImportOwnership).

// ImportRepositoryMetadataKey is the gRPC metadata header that carries the id of the
// Repository the import reconciler is reconciling. It is deliberately separate from
// any repository_id field on a request body, which the server ignores.
const ImportRepositoryMetadataKey = "x-hypershell-import-repository-id"

// ImportCommitMetadataKey is the gRPC metadata header that carries the commit from
// which the import reads the resource it creates or updates (data-model.spec.md
// PLAT-DATA-11, "Source commit"). The API server sets source_commit_sha only from
// it and ignores a source_commit_sha in a request body.
const ImportCommitMetadataKey = "x-hypershell-import-commit-sha"

// ImportRepositoryResolver reports whether a Repository id names a real, registered
// Repository. It is implemented by the repositories plugin and is nil when that
// plugin is not registered, in which case import writes cannot be authorized.
type ImportRepositoryResolver interface {
	RepositoryExists(ctx context.Context, repositoryID string) (bool, error)
	// RepositoryImport reports the computed import_source and the
	// verified_commit_sha of a Repository (data-model.spec.md PLAT-DATA-38,
	// PLAT-DATA-44, "Import source"). A Repository with no computed status has
	// the import_source none.
	RepositoryImport(ctx context.Context, repositoryID string) (RepositoryImportState, error)
}

// ImportWriteLocker is an optional capability of an ImportRepositoryResolver:
// it takes the shared import lock of a Repository for the transaction of an
// import write, without waiting, so the write is serialized with a delete of
// the Repository (data-model.spec.md PLAT-DATA-46, "Import writes"). Only
// import writes take it; reads use the lock-free RepositoryExists.
type ImportWriteLocker interface {
	LockForImportWrite(ctx context.Context, repositoryID string) error
}

// Values of a Repository's import_source (data-model.spec.md PLAT-DATA-44,
// "Import source"). They equal the repoverify constants of the same meaning.
const (
	ImportSourceVerifiedCommit = "verified_commit"
	ImportSourceLegacy         = "legacy"
	ImportSourceNone           = "none"
)

// RepositoryImportState is the import state of a Repository that the import
// gate reads.
type RepositoryImportState struct {
	// Source is the computed import_source.
	Source string
	// VerifiedCommitSHA is the Repository's verified_commit_sha; empty before
	// the first matching observation.
	VerifiedCommitSHA string
}

// ImportAllowed is the import_allowed of the Repository: true when
// import_source is not none.
func (s RepositoryImportState) ImportAllowed() bool {
	return s.Source != "" && s.Source != ImportSourceNone
}

// importExtKindServices are the ext-kind gRPC services whose writes the declarative
// import reconciler owns. Each carries a repository_id ownership mark. RepositoryService
// is intentionally excluded: a Repository is the owner (it has no ownership mark) and
// is registered and managed by an admin over HTTP, not created/pruned by the import.
var importExtKindServices = map[string]struct{}{
	"SandboxTemplateService": {},
	"ProviderSpecService":    {},
	"ProviderBindingService": {},
	"InferenceRouteService":  {},
	"SecretSourceService":    {},
	"CITrustService":         {},
}

// isImportExtKindService reports whether service is one of the owned import ext kinds.
func isImportExtKindService(service string) bool {
	_, ok := importExtKindServices[service]
	return ok
}

// importOnlyServices are the gRPC services whose every method, reads included, is
// the declarative-import reconciler's exclusive path. PlatformServiceAccountService
// is the import write path of imported platform service accounts (PLAT-PSA-28): a
// user caller, a platform:admin included, and a bootstrap-allowlisted account that
// is not a registered control plane are refused on every method.
var importOnlyServices = map[string]struct{}{
	"PlatformServiceAccountService": {},
}

// IsImportOnlyMethod reports whether fullMethod belongs to a service whose every
// method requires import authorization (importOnlyServices).
func IsImportOnlyMethod(fullMethod string) bool {
	service, _, ok := splitHypershellMethod(fullMethod)
	if !ok {
		return false
	}
	_, only := importOnlyServices[service]
	return only
}

// IsRepositoryWrite reports whether fullMethod is a write (non-read) method of
// RepositoryService. Repositories are registered and managed over HTTP; over gRPC
// only the registered control plane's status-only UpdateRepository is authorized
// (SEC-RBAC-38), so the interceptor keeps the bootstrap allowlist off these writes.
func IsRepositoryWrite(fullMethod string) bool {
	service, method, ok := splitHypershellMethod(fullMethod)
	return ok && service == "RepositoryService" && !isReadMethodName(method)
}

// IsImportExtKindWrite reports whether fullMethod is a write (non-read) method on an
// owned import ext kind. The gRPC interceptor uses it to keep the bootstrap-service-
// account allowlist exemption from reaching these writes: an allowlisted account that
// is not a registered control plane is not an import reconciler.
func IsImportExtKindWrite(fullMethod string) bool {
	service, method, ok := splitHypershellMethod(fullMethod)
	return ok && isImportExtKindService(service) && !isReadMethodName(method)
}

// ImportRepositoryIDFromContext returns the reconciled Repository id carried in the
// trusted gRPC metadata, or "" when absent.
func ImportRepositoryIDFromContext(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	values := md.Get(ImportRepositoryMetadataKey)
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

// ImportCommitSHAFromContext returns the import commit carried in the trusted gRPC
// metadata, trimmed and lowercased, or "" when absent. It does not validate the
// value: the authorizer refuses a value that is not 40 hexadecimal characters
// (ValidImportCommitSHA).
func ImportCommitSHAFromContext(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	values := md.Get(ImportCommitMetadataKey)
	if len(values) == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(values[0]))
}

// ValidImportCommitSHA reports whether sha is a commit of 40 hexadecimal
// characters, the form of x-hypershell-import-commit-sha.
func ValidImportCommitSHA(sha string) bool {
	if len(sha) != 40 {
		return false
	}
	for i := 0; i < len(sha); i++ {
		c := sha[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// ImportSourceCommit returns the source_commit_sha that a create or update handler
// of an importable Kind SHALL store (PLAT-DATA-11, "Source commit"). current is the
// stored value (nil on create). Outside an import context (no reconciled-Repository
// metadata, for example a control-plane status write-back) the stored value is
// kept. An import write stores the commit of its metadata, or nil when it carries
// none (a legacy import) or a value that is not a 40-hex commit, which the
// authorizer refuses first. A client value in a request body is never used.
func ImportSourceCommit(ctx context.Context, current *string) *string {
	if ImportRepositoryIDFromContext(ctx) == "" {
		return current
	}
	sha := ImportCommitSHAFromContext(ctx)
	if !ValidImportCommitSHA(sha) {
		return nil
	}
	return &sha
}

// MaxImportSourcePathBytes is the longest source_path, in bytes, that an import
// write may carry (PLAT-DATA-11, "Source path").
const MaxImportSourcePathBytes = 1024

// ValidateImportSourcePath checks the source_path of an import write
// (PLAT-DATA-11, "Source path"). The empty path is valid: no file of the
// repository declared the resource. A path longer than MaxImportSourcePathBytes,
// a path that starts with "/", contains "\", a character from U+0000 to U+001F,
// or U+007F, or has an empty, "." or ".." segment is InvalidArgument.
func ValidateImportSourcePath(path string) error {
	if path == "" {
		return nil
	}
	if len(path) > MaxImportSourcePathBytes {
		return status.Errorf(codes.InvalidArgument, "source_path must be at most %d bytes", MaxImportSourcePathBytes)
	}
	if strings.HasPrefix(path, "/") {
		return status.Error(codes.InvalidArgument, "source_path must be relative to the repository root and must not start with /")
	}
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == '\\' {
			return status.Error(codes.InvalidArgument, "source_path must use / as the only separator and must not contain \\")
		}
		if c < 0x20 || c == 0x7f {
			return status.Error(codes.InvalidArgument, "source_path must not contain a control character")
		}
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return status.Error(codes.InvalidArgument, "source_path must not have an empty, \".\", or \"..\" segment")
		}
	}
	return nil
}

// ImportSourcePath returns the source_path that a create or update handler of
// an importable Kind SHALL store (PLAT-DATA-11, "Source path"; SEC-RBAC-09).
// requested is the source_path field of the gRPC request and current is the
// stored value (nil on create). Outside an import context (no reconciled-
// Repository metadata, for example a control-plane status write-back) the
// request value is ignored and the stored value is kept. An import write,
// legacy imports included, stores the requested path, or the empty path when the
// request carries none; an invalid path is InvalidArgument, and the caller SHALL
// return it before it writes anything. A REST client value is never passed here.
func ImportSourcePath(ctx context.Context, requested *string, current *string) (*string, error) {
	if ImportRepositoryIDFromContext(ctx) == "" {
		return current, nil
	}
	path := ""
	if requested != nil {
		path = *requested
	}
	if err := ValidateImportSourcePath(path); err != nil {
		return nil, err
	}
	return &path, nil
}

// authorizeImportWrite decides a control-plane write to an owned import ext kind. It
// requires the reconciled-Repository metadata to be present and to name a real
// Repository; a missing resolver or a lookup failure is Unavailable (retryable),
// never a silent grant.
func authorizeImportWrite(ctx context.Context, imports ImportRepositoryResolver) error {
	return authorizeImportBindingLocked(ctx, imports, true)
}

// authorizeImportBinding is authorizeImportWrite for an import-scoped read: it
// checks the reconciled-Repository binding the same way, but takes no import
// lock, so a read is not refused while a delete of the Repository runs.
func authorizeImportBinding(ctx context.Context, imports ImportRepositoryResolver) error {
	return authorizeImportBindingLocked(ctx, imports, false)
}

func authorizeImportBindingLocked(ctx context.Context, imports ImportRepositoryResolver, lock bool) error {
	repositoryID := ImportRepositoryIDFromContext(ctx)
	if repositoryID == "" {
		// No reconciled-Repository binding: this is not an authorized import write.
		return denied()
	}
	if imports == nil {
		return status.Error(codes.Unavailable, "repository registry unavailable; cannot verify the reconciled repository")
	}
	if locker, ok := imports.(ImportWriteLocker); ok && lock {
		if err := locker.LockForImportWrite(ctx, repositoryID); err != nil {
			// A delete of the Repository is in progress, or the lock failed:
			// retryable, never a grant.
			return status.Error(codes.Unavailable, "the reconciled repository is locked by a delete in progress; retry the import write")
		}
	}
	exists, err := imports.RepositoryExists(ctx, repositoryID)
	if err != nil {
		return status.Error(codes.Unavailable, "repository lookup failed; cannot verify the reconciled repository")
	}
	if !exists {
		return denied()
	}
	return nil
}

// ImportNotVerifiedReason starts the message of an import create or update that
// the import gate refuses (SEC-RBAC-09, "Declarative-import writes").
const ImportNotVerifiedReason = "repository_not_verified"

// ImportCommitNotVerifiedReason starts the message of an import create or
// update whose commit metadata is not the verified commit of a Repository that
// imports at its verified commit (SEC-RBAC-09, PLAT-DATA-11 "Source commit").
const ImportCommitNotVerifiedReason = "repository_commit_not_verified"

// authorizeImportSpecWrite is authorizeImportWrite for an import write of an
// importable Kind. A create or update is also refused with FailedPrecondition
// when the reconciled Repository's import_allowed is false (SEC-RBAC-09.11),
// and is held to the commit gate (authorizeImportCommit, SEC-RBAC-09.12). A
// delete is gated by neither rule.
func authorizeImportSpecWrite(ctx context.Context, imports ImportRepositoryResolver, method string) error {
	if err := authorizeImportWrite(ctx, imports); err != nil {
		return err
	}
	if strings.HasPrefix(method, "Delete") {
		return nil
	}
	if err := validateImportCommitMetadata(ctx); err != nil {
		return err
	}
	state, err := lookupRepositoryImport(ctx, imports)
	if err != nil {
		return err
	}
	if !state.ImportAllowed() {
		return status.Error(codes.FailedPrecondition, ImportNotVerifiedReason+": the reconciled repository's import is not allowed")
	}
	return checkImportCommit(ctx, state)
}

// authorizeImportCommit is the commit gate of an import create or update
// (SEC-RBAC-09.12, PLAT-DATA-11 "Source commit") for a Kind whose import_allowed
// gate runs in its handler (PlatformServiceAccount, PLAT-PSA-28): a commit
// metadata value that is not 40 hexadecimal characters is InvalidArgument, and
// for a Repository whose import_source is verified_commit a write whose commit
// metadata is absent or is not the verified_commit_sha is FailedPrecondition
// repository_commit_not_verified. A legacy import needs no commit metadata. The
// caller runs authorizeImportWrite first and does not call it for a delete.
func authorizeImportCommit(ctx context.Context, imports ImportRepositoryResolver) error {
	if err := validateImportCommitMetadata(ctx); err != nil {
		return err
	}
	state, err := lookupRepositoryImport(ctx, imports)
	if err != nil {
		return err
	}
	return checkImportCommit(ctx, state)
}

// validateImportCommitMetadata refuses a commit metadata value that is present
// but not 40 hexadecimal characters.
func validateImportCommitMetadata(ctx context.Context) error {
	if sha := ImportCommitSHAFromContext(ctx); sha != "" && !ValidImportCommitSHA(sha) {
		return status.Errorf(codes.InvalidArgument, "%s must be a commit of 40 hexadecimal characters", ImportCommitMetadataKey)
	}
	return nil
}

// lookupRepositoryImport reads the import state of the reconciled Repository.
// A failed lookup is Unavailable, never a grant.
func lookupRepositoryImport(ctx context.Context, imports ImportRepositoryResolver) (RepositoryImportState, error) {
	if imports == nil {
		return RepositoryImportState{}, status.Error(codes.Unavailable, "repository registry unavailable; cannot verify the reconciled repository")
	}
	state, err := imports.RepositoryImport(ctx, ImportRepositoryIDFromContext(ctx))
	if err != nil {
		return RepositoryImportState{}, status.Error(codes.Unavailable, "repository import status lookup failed; cannot verify the reconciled repository")
	}
	return state, nil
}

// checkImportCommit refuses a write of a Repository that imports at its
// verified commit when the commit metadata is absent or is not that commit.
func checkImportCommit(ctx context.Context, state RepositoryImportState) error {
	if state.Source != ImportSourceVerifiedCommit {
		return nil
	}
	sha := ImportCommitSHAFromContext(ctx)
	if sha == "" || state.VerifiedCommitSHA == "" || sha != strings.ToLower(state.VerifiedCommitSHA) {
		return status.Error(codes.FailedPrecondition, ImportCommitNotVerifiedReason+
			": the import commit is not the verified commit of the reconciled repository")
	}
	return nil
}

// EnforceImportOwnership verifies, in a write handler for an owned import ext kind,
// that the target resource is owned by the reconciled Repository. existing is the
// target's current ownership mark (nil for a resource created directly through REST
// or hsctl apply). When there is an import context (a reconciled-Repository id in
// metadata), a write is refused unless the target is already owned by that same
// Repository; a resource owned by a different Repository, or unowned, is refused so
// the import cannot adopt or prune resources it does not own. With no import context
// (for example a direct write with RBAC disabled) this is a no-op.
func EnforceImportOwnership(ctx context.Context, existing *string) error {
	repositoryID := ImportRepositoryIDFromContext(ctx)
	if repositoryID == "" {
		return nil
	}
	if existing == nil || *existing != repositoryID {
		return denied()
	}
	return nil
}

// ImportOwnershipMark returns the ownership mark a create handler for an owned import
// ext kind SHALL persist: the reconciled Repository id from trusted metadata, or nil
// when there is no import context. It deliberately ignores any client-supplied
// repository_id on the request body so ownership cannot be forged.
func ImportOwnershipMark(ctx context.Context) *string {
	repositoryID := ImportRepositoryIDFromContext(ctx)
	if repositoryID == "" {
		return nil
	}
	return &repositoryID
}
