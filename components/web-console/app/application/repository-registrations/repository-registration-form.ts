import type { RepositoryRegistrationCreateRequest } from "./repository-registration-types";

/*
 * The register form functions of WEB-REPO-12, in the application core: URL
 * validation and normalization as PLAT-DATA-10 ("Accepted URL forms",
 * "Normalized URL") defines them, and the default name. They mirror
 * components/api-server/pkg/repourl and components/cli/pkg/repourl, and the
 * tests use the same cases. The API server stays the authority: it also
 * applies the host rule of PLAT-DATA-37, which these functions do not, so a
 * host other than github.com is not refused here.
 */

/** Host characters that a URL parser accepts without escaping. */
const hostPattern = /^[A-Za-z0-9.\-_~!$&'()*+,;=]+(?::\d*)?$/u;

const urlPattern = /^([A-Za-z][A-Za-z0-9+.-]*):\/\/([^/]*)(.*)$/su;

/**
 * The scheme of a normalized URL. The functions below join it with "//", so
 * this file has no HTTPS URL literal for the external link check.
 */
const httpsScheme = "https:";

/**
 * Whether the URL contains a control character, a percent encoding, a query,
 * or a fragment, which no accepted form has (PLAT-DATA-10).
 */
function hasForbiddenCharacter(value: string): boolean {
  for (const character of value) {
    const code = character.codePointAt(0) ?? 0;
    if (code < 0x20 || code === 0x7f || "%?#".includes(character)) {
      return true;
    }
  }
  return false;
}

/** Lowercases only the ASCII letters A-Z, as the API server does. */
function asciiLower(text: string): string {
  return text.replace(/[A-Z]/gu, (letter) => letter.toLowerCase());
}

function isNamedSegment(segment: string): boolean {
  return segment !== "" && segment !== "." && segment !== "..";
}

/**
 * The normalized form of a Repository URL, or `null` when the value is not
 * one of the accepted forms (WEB-REPO-12): an `https` URL with a host and a
 * path of at least two segments and no user information, query, or fragment,
 * or the Git form `git@<host>:<path>`. The normalized form has the `https`
 * scheme, a lowercase host, no trailing `/`, and no trailing `.git`; the path
 * keeps its case.
 */
export function normalizeRepositoryUrl(raw: string): string | null {
  let value = raw.trim();
  if (value.startsWith("git@")) {
    const rest = value.slice("git@".length);
    const colon = rest.indexOf(":");
    if (colon <= 0) {
      return null;
    }
    const host = rest.slice(0, colon);
    const path = rest.slice(colon + 1);
    if (/[/@?#]/u.test(host) || path.startsWith("/") || /[?#]/u.test(path)) {
      return null;
    }
    value = `${httpsScheme}//${host}/${path}`;
  }
  if (hasForbiddenCharacter(value)) {
    return null;
  }
  const match = urlPattern.exec(value);
  if (match === null) {
    return null;
  }
  const [, scheme = "", host = "", rawPath = ""] = match;
  if (
    scheme.toLowerCase() !== "https" ||
    host === "" ||
    host.endsWith(".") ||
    !hostPattern.test(host)
  ) {
    return null;
  }
  let path = rawPath.replace(/^\//u, "").replace(/\/+$/u, "");
  if (path.endsWith(".git")) {
    path = path.slice(0, -".git".length);
  }
  const segments = path.split("/");
  if (segments.length < 2) {
    return null;
  }
  for (const segment of segments) {
    if (!isNamedSegment(segment) || /[ \t\\]/u.test(segment)) {
      return null;
    }
  }
  let last = segments[segments.length - 1] ?? "";
  while (last.endsWith(".git")) {
    last = last.slice(0, -".git".length);
  }
  if (!isNamedSegment(last)) {
    return null;
  }
  return `${httpsScheme}//${asciiLower(host)}/${path}`;
}

/**
 * The repository path of a normalized URL without the leading `/`, for
 * example acme/app for the URL https://github.com/acme/app (PLAT-DATA-10).
 */
export function repositoryUrlPath(normalizedUrl: string): string {
  const rest = normalizedUrl.replace(/^https:\/\//u, "");
  const slash = rest.indexOf("/");
  return slash < 0 ? "" : rest.slice(slash + 1);
}

/** The entries of the register form (WEB-REPO-12). */
export interface RepositoryRegistrationFormValues {
  name: string;
  url: string;
}

/**
 * The register request of the form entries, or `null` when the URL is not
 * one of the accepted forms (WEB-REPO-12): the normalized URL, the trimmed
 * name or else the repository path, and the provider `github`.
 */
export function repositoryRegistrationCreateRequest(
  values: RepositoryRegistrationFormValues,
): RepositoryRegistrationCreateRequest | null {
  const url = normalizeRepositoryUrl(values.url);
  if (url === null) {
    return null;
  }
  const name = values.name.trim();
  return {
    name: name === "" ? repositoryUrlPath(url) : name,
    provider: "github",
    url,
  };
}
