import { externalLinkUrls } from "./external-links";

/*
 * Repository source links (WEB-UIEX-10; data-model.spec.md PLAT-DATA-11,
 * "Source links", and PLAT-DATA-45, "Encoding", "New-file link", "Edit link",
 * "View link"). This is the one function that builds every forge link that
 * points into a repository: the view, edit, and import-root links of an
 * imported resource, and the view, edit, and new-file links of the
 * registration file. It has no React dependency. It takes only the
 * `Repository` fields that the rules name and the `source_path` and
 * `source_commit_sha` of the resource, and never a host, path, or ref from any
 * other value. Its output is data: it never enters a probe, log, URL, or query
 * key.
 */

/** The `Repository` fields that the link rules read (WEB-UIEX-10). */
export interface RepositoryLinkContext {
  /** `forge_default_branch`; empty when the forge has not reported it. */
  forgeDefaultBranch: string;
  /** `forge_full_name` (`<owner>/<name>`); empty when not read yet. */
  forgeFullName: string;
  /** `import_path`; the import root of a `legacy` import. */
  importPath: string;
  /** `import_source`: `verified_commit` or `legacy`. */
  importSource: string;
  /** `provider`, for example `github`. */
  provider: string;
  /** The normalized `url` of the `Repository`. */
  url: string;
  /** `verified_commit_sha`; empty when the registration is not verified. */
  verifiedCommitSha: string;
}

/** The declaration fields of an imported resource (PLAT-DATA-11). */
export interface RepositoryResourceSource {
  /** `source_commit_sha`; empty when absent. */
  sourceCommitSha: string;
  /** `source_path`; empty when no file of the repository declares it. */
  sourcePath: string;
}

/** The links of an imported resource (PLAT-DATA-11, "Source links"). */
export type RepositorySourceLinks =
  | {
      /** The edit link on the default branch, or null. */
      editUrl: string | null;
      kind: "file";
      /** The repository-relative path, shown as text and in link names. */
      path: string;
      /** The view link at the imported commit, or null. */
      viewUrl: string | null;
    }
  | {
      /** The import root, `.hypershell` or the legacy `import_path`. */
      importRoot: string;
      kind: "import_root";
      viewUrl: string;
    }
  | { kind: "none" };

/** The links of the registration file (PLAT-DATA-45). */
export interface RegistrationFileLinks {
  /** Edit link on the default branch (PLAT-DATA-45, "Edit link"). */
  editUrl: string | null;
  /** New-file link, only when the new-file input is given. */
  newFileUrl: string | null;
  /** View link at `verified_commit_sha` (PLAT-DATA-45, "View link"). */
  viewAtVerifiedCommitUrl: string | null;
  /** View link on the default branch (PLAT-DATA-45, "View link"). */
  viewUrl: string | null;
}

export const registrationFilePath = ".hypershell/registration.yaml";

const verifiedImportRoot = ".hypershell";
const githubHost = "github.com";
const commitSha = /^[0-9a-fA-F]{40}$/u;
const unsafeSegments = new Set(["", ".", ".."]);
const fullNamePart = /^[A-Za-z0-9._-]{1,100}$/u;
const utf8 = new TextEncoder();

function isUnreserved(byte: number): boolean {
  return (
    (byte >= 0x41 && byte <= 0x5a) ||
    (byte >= 0x61 && byte <= 0x7a) ||
    (byte >= 0x30 && byte <= 0x39) ||
    byte === 0x2d ||
    byte === 0x2e ||
    byte === 0x5f ||
    byte === 0x7e
  );
}

/**
 * `Encode(v)` of PLAT-DATA-45: each UTF-8 byte other than an RFC 3986
 * unreserved character as `%` and two uppercase hexadecimal digits.
 */
export function encodeForgeComponent(value: string): string {
  let out = "";
  for (const byte of utf8.encode(value)) {
    out += isUnreserved(byte)
      ? String.fromCharCode(byte)
      : `%${byte.toString(16).toUpperCase().padStart(2, "0")}`;
  }
  return out;
}

/** `Path(v)` of PLAT-DATA-45: each `/`-separated segment encoded. */
export function encodeForgePath(value: string): string {
  return value.split("/").map(encodeForgeComponent).join("/");
}

function parseUrl(value: string): URL | null {
  try {
    return new URL(value);
  } catch {
    return null;
  }
}

/** A `<owner>/<name>` with the PLAT-DATA-40 form of `forge_full_name`. */
function validRepositoryPath(value: string): boolean {
  const parts = value.split("/");
  return (
    parts.length === 2 &&
    parts.every(
      (part) => fullNamePart.test(part) && part !== "." && part !== "..",
    )
  );
}

/** The repository path of the normalized `url` (PLAT-DATA-10). */
function repositoryPathOfUrl(url: URL): string {
  let path = url.pathname.replace(/^\/+/u, "").replace(/\/+$/u, "");
  if (path.endsWith(".git")) {
    path = path.slice(0, -".git".length);
  }
  return path;
}

interface ForgeBase {
  base: string;
  host: string;
  provider: "forgejo" | "github";
}

/** The repository base of PLAT-DATA-11 ("Source links"), or null. */
function forgeBase(repository: RepositoryLinkContext): ForgeBase | null {
  const url = parseUrl(repository.url);
  if (url === null) {
    return null;
  }
  const repo =
    repository.forgeFullName !== ""
      ? repository.forgeFullName
      : repositoryPathOfUrl(url);
  if (!validRepositoryPath(repo)) {
    return null;
  }
  if (repository.provider === "github") {
    if (url.hostname.toLowerCase() !== githubHost) {
      return null;
    }
    return {
      base: `${externalLinkUrls.gitHub}${encodeForgePath(repo)}`,
      host: githubHost,
      provider: "github",
    };
  }
  if (repository.provider === "forgejo") {
    if (
      url.protocol !== "https:" ||
      url.username !== "" ||
      url.password !== ""
    ) {
      return null;
    }
    return {
      base: `${url.origin}/${encodeForgePath(repo)}`,
      host: url.hostname.toLowerCase(),
      provider: "forgejo",
    };
  }
  return null;
}

/**
 * Returns the URL when it is `https`, has no user information, and has the
 * expected host; otherwise null (WEB-UIEX-10, "One link function").
 */
function safeUrl(value: string, host: string): string | null {
  const url = parseUrl(value);
  if (
    url?.protocol !== "https:" ||
    url.username !== "" ||
    url.password !== "" ||
    url.hostname.toLowerCase() !== host
  ) {
    return null;
  }
  return value;
}

interface ViewRef {
  kind: "branch" | "commit";
  ref: string;
}

function viewRefOf(sourceCommitSha: string, branch: string): ViewRef | null {
  if (commitSha.test(sourceCommitSha)) {
    return { kind: "commit", ref: sourceCommitSha };
  }
  if (branch !== "") {
    return { kind: "branch", ref: branch };
  }
  return null;
}

function viewUrlOf(base: ForgeBase, ref: ViewRef, path: string): string {
  const refPath = encodeForgePath(ref.ref);
  const target = encodeForgePath(path);
  if (base.provider === "github") {
    return `${base.base}/blob/${refPath}/${target}`;
  }
  return ref.kind === "commit"
    ? `${base.base}/src/commit/${refPath}/${target}`
    : `${base.base}/src/branch/${refPath}/${target}`;
}

function treeUrlOf(base: ForgeBase, ref: ViewRef, path: string): string {
  const refPath = encodeForgePath(ref.ref);
  const target = encodeForgePath(path);
  if (base.provider === "github") {
    return `${base.base}/tree/${refPath}/${target}`;
  }
  return ref.kind === "commit"
    ? `${base.base}/src/commit/${refPath}/${target}`
    : `${base.base}/src/branch/${refPath}/${target}`;
}

function editUrlOf(base: ForgeBase, branch: string, path: string): string {
  const segment = base.provider === "github" ? "edit" : "_edit";
  return `${base.base}/${segment}/${encodeForgePath(branch)}/${encodeForgePath(path)}`;
}

/**
 * The import root of PLAT-DATA-11 ("Source links", "Import root"): the legacy
 * `import_path` or `.hypershell`, without a leading or trailing `/`, and
 * `.hypershell` when that is empty. It is the subtree that the import reads.
 */
export function repositoryImportRoot(
  repository: RepositoryLinkContext,
): string {
  if (repository.importSource !== "legacy") {
    return verifiedImportRoot;
  }
  const root = trimSlashes(repository.importPath);
  return root === "" ? verifiedImportRoot : root;
}

function trimSlashes(value: string): string {
  return value.replace(/^\/+/u, "").replace(/\/+$/u, "");
}

/**
 * Whether a source path, import root, or branch can be part of a link
 * (PLAT-DATA-11, "Source links", "Segments"): not empty, no empty, `.`, or `..`
 * segment, and no `\`.
 */
function isSafeForgePath(value: string): boolean {
  if (value === "" || value.includes("\\")) {
    return false;
  }
  return value.split("/").every((segment) => !unsafeSegments.has(segment));
}

/**
 * The source links of an imported resource (PLAT-DATA-11, "Source links"):
 * view and edit links of its file, or the view link of the import root when no
 * file of the repository declares it, or none.
 */
export function buildRepositorySourceLinks(
  repository: RepositoryLinkContext,
  source: RepositoryResourceSource,
): RepositorySourceLinks {
  const base = forgeBase(repository);
  if (base === null) {
    return { kind: "none" };
  }
  const branch = isSafeForgePath(repository.forgeDefaultBranch)
    ? repository.forgeDefaultBranch
    : "";
  const ref = viewRefOf(source.sourceCommitSha, branch);
  if (source.sourcePath !== "") {
    if (!isSafeForgePath(source.sourcePath)) {
      return { kind: "none" };
    }
    const viewUrl =
      ref === null
        ? null
        : safeUrl(viewUrlOf(base, ref, source.sourcePath), base.host);
    const editUrl =
      branch === ""
        ? null
        : safeUrl(editUrlOf(base, branch, source.sourcePath), base.host);
    if (viewUrl === null && editUrl === null) {
      return { kind: "none" };
    }
    return {
      editUrl,
      kind: "file",
      path: source.sourcePath,
      viewUrl,
    };
  }
  const importRoot = repositoryImportRoot(repository);
  if (ref === null || !isSafeForgePath(importRoot)) {
    return { kind: "none" };
  }
  const viewUrl = safeUrl(treeUrlOf(base, ref, importRoot), base.host);
  return viewUrl === null
    ? { kind: "none" }
    : { importRoot, kind: "import_root", viewUrl };
}

/** The input of the registration file links (PLAT-DATA-45). */
export interface RegistrationFileLinkInput {
  forgeDefaultBranch: string;
  forgeFullName: string;
  /** The file content and commit message of the new-file link, when wanted. */
  newFile?: { commitMessage: string; fileContent: string };
  verifiedCommitSha: string;
}

/**
 * The view, edit, and new-file links of `.hypershell/registration.yaml`
 * (PLAT-DATA-45). The guidance function of WEB-REPO-06 decides which of them a
 * guidance kind shows.
 */
export function buildRegistrationFileLinks(
  input: RegistrationFileLinkInput,
): RegistrationFileLinks {
  const none: RegistrationFileLinks = {
    editUrl: null,
    newFileUrl: null,
    viewAtVerifiedCommitUrl: null,
    viewUrl: null,
  };
  if (!validRepositoryPath(input.forgeFullName)) {
    return none;
  }
  const base = `${externalLinkUrls.gitHub}${encodeForgePath(input.forgeFullName)}`;
  const file = encodeForgePath(registrationFilePath);
  const viewAtVerifiedCommitUrl = commitSha.test(input.verifiedCommitSha)
    ? safeUrl(
        `${base}/blob/${encodeForgePath(input.verifiedCommitSha)}/${file}`,
        githubHost,
      )
    : null;
  if (!isSafeForgePath(input.forgeDefaultBranch)) {
    return { ...none, viewAtVerifiedCommitUrl };
  }
  const branch = encodeForgePath(input.forgeDefaultBranch);
  const newFileUrl =
    input.newFile === undefined
      ? null
      : safeUrl(
          `${base}/new/${branch}` +
            `?filename=${encodeForgeComponent(registrationFilePath)}` +
            `&value=${encodeForgeComponent(input.newFile.fileContent)}` +
            `&message=${encodeForgeComponent(input.newFile.commitMessage)}`,
          githubHost,
        );
  return {
    editUrl: safeUrl(`${base}/edit/${branch}/${file}`, githubHost),
    newFileUrl,
    viewAtVerifiedCommitUrl,
    viewUrl: safeUrl(`${base}/blob/${branch}/${file}`, githubHost),
  };
}
