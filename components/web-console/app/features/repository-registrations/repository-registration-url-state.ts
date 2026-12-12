import {
  defaultRepositoryRegistrationListRequest,
  repositoryRegistrationMaxPage,
  repositoryRegistrationPageSizes,
  repositoryRegistrationSearchMaxLength,
  repositoryRegistrationSortFields,
  repositoryVerificationStates,
  type RepositoryRegistrationListRequest,
  type RepositoryRegistrationPageSize,
  type RepositoryRegistrationSortField,
  type RepositoryVerificationState,
} from "../../application/repository-registrations/repository-registration-types";

function isOneOf<Value extends string>(
  values: readonly Value[],
  candidate: string | null,
): candidate is Value {
  return (
    candidate !== null && (values as readonly string[]).includes(candidate)
  );
}

function parsePage(value: string | null): number {
  if (value === null || !/^\d{1,9}$/u.test(value)) {
    return defaultRepositoryRegistrationListRequest.page;
  }
  const page = Number.parseInt(value, 10);
  return page >= 1 && page <= repositoryRegistrationMaxPage
    ? page
    : defaultRepositoryRegistrationListRequest.page;
}

function parseSize(value: string | null): RepositoryRegistrationPageSize {
  if (value === null || !/^\d{1,3}$/u.test(value)) {
    return defaultRepositoryRegistrationListRequest.size;
  }
  const size = Number(value);
  return (
    repositoryRegistrationPageSizes.find((option) => option === size) ??
    defaultRepositoryRegistrationListRequest.size
  );
}

/**
 * Reads the collection state from validated URL search parameters
 * (WEB-REPO-02, WEB-DATA-02). An invalid value falls back to its default.
 */
export function parseRepositoryRegistrationListState(
  params: URLSearchParams,
): RepositoryRegistrationListRequest {
  const search = params.get("search");
  const state = params.get("state");
  const sort = params.get("sort");
  const order = params.get("order");
  return {
    order:
      order === "asc" || order === "desc"
        ? order
        : defaultRepositoryRegistrationListRequest.order,
    page: parsePage(params.get("page")),
    search:
      search !== null && search.length <= repositoryRegistrationSearchMaxLength
        ? search
        : defaultRepositoryRegistrationListRequest.search,
    size: parseSize(params.get("size")),
    sort: isOneOf<RepositoryRegistrationSortField>(
      repositoryRegistrationSortFields,
      sort,
    )
      ? sort
      : defaultRepositoryRegistrationListRequest.sort,
    ...(isOneOf<RepositoryVerificationState>(
      repositoryVerificationStates,
      state,
    )
      ? { state }
      : {}),
  };
}

const ownedParameters = ["search", "state", "sort", "order", "page", "size"];

/**
 * Writes the collection state to URL search parameters, omitting every value
 * that equals its default and dropping invalid values (WEB-REPO-02).
 * Unrelated parameters are kept.
 */
export function writeRepositoryRegistrationListState(
  previous: URLSearchParams,
  state: RepositoryRegistrationListRequest,
): URLSearchParams {
  const next = new URLSearchParams(previous);
  for (const name of ownedParameters) {
    next.delete(name);
  }
  const defaults = defaultRepositoryRegistrationListRequest;
  const entries: readonly [string, string, string][] = [
    ["search", state.search, defaults.search],
    ["state", state.state ?? "", ""],
    ["sort", state.sort, defaults.sort],
    ["order", state.order, defaults.order],
    ["page", String(state.page), String(defaults.page)],
    ["size", String(state.size), String(defaults.size)],
  ];
  for (const [name, value, fallback] of entries) {
    if (value !== fallback) {
      next.set(name, value);
    }
  }
  return next;
}

/** True when the URL holds a parameter that the state does not reproduce. */
export function hasInvalidRepositoryRegistrationListState(
  params: URLSearchParams,
): boolean {
  const normalized = writeRepositoryRegistrationListState(
    params,
    parseRepositoryRegistrationListState(params),
  );
  return ownedParameters.some(
    (name) => normalized.get(name) !== params.get(name),
  );
}

/** True when a search or filter is active (WEB-REPO-03 filtered empty). */
export function hasActiveRepositoryRegistrationFilters(
  state: Pick<RepositoryRegistrationListRequest, "search" | "state">,
): boolean {
  return state.search.trim().length > 0 || state.state !== undefined;
}
