import {
  defaultRepositoryRegistrationListRequest,
  repositoryRegistrationPageSizes,
  repositoryRegistrationSearchMaxLength,
  repositoryRegistrationSortFields,
  repositoryVerificationStates,
  type RepositoryRegistrationListRequest,
} from "../../application/repository-registrations/repository-registration-types";
import {
  enumParameter,
  hasInvalidUrlState,
  optionalEnumParameter,
  pageParameter,
  pageSizeParameter,
  readUrlState,
  textParameter,
  writeUrlState,
} from "../../lib/url-state";

/*
 * The collection page URL parameters (WEB-REPO-02), read and written through
 * the shared URL-state module (WEB-DATA-05). The module's page limit is
 * repositoryRegistrationMaxPage.
 */
const repositoryRegistrationUrlStateSchema = {
  search: textParameter("search", repositoryRegistrationSearchMaxLength),
  state: optionalEnumParameter("state", repositoryVerificationStates),
  sort: enumParameter(
    "sort",
    repositoryRegistrationSortFields,
    defaultRepositoryRegistrationListRequest.sort,
  ),
  order: enumParameter(
    "order",
    ["asc", "desc"],
    defaultRepositoryRegistrationListRequest.order,
  ),
  page: pageParameter("page"),
  size: pageSizeParameter(
    "size",
    repositoryRegistrationPageSizes,
    defaultRepositoryRegistrationListRequest.size,
  ),
};

/**
 * Reads the collection state from validated URL search parameters
 * (WEB-REPO-02, WEB-DATA-05). An invalid value falls back to its default.
 */
export function parseRepositoryRegistrationListState(
  params: URLSearchParams,
): RepositoryRegistrationListRequest {
  const { state, ...request } = readUrlState(
    repositoryRegistrationUrlStateSchema,
    params,
  );
  return state === undefined ? request : { ...request, state };
}

/**
 * Writes the collection state to URL search parameters, omitting every value
 * that equals its default (WEB-REPO-02). Unrelated parameters are kept.
 */
export function writeRepositoryRegistrationListState(
  previous: URLSearchParams,
  state: RepositoryRegistrationListRequest,
): URLSearchParams {
  return writeUrlState(repositoryRegistrationUrlStateSchema, previous, {
    ...state,
    state: state.state,
  });
}

/** True when the URL holds a parameter that the state does not reproduce. */
export function hasInvalidRepositoryRegistrationListState(
  params: URLSearchParams,
): boolean {
  return hasInvalidUrlState(repositoryRegistrationUrlStateSchema, params);
}

/** True when a search or filter is active (WEB-REPO-03 filtered empty). */
export function hasActiveRepositoryRegistrationFilters(
  state: Pick<RepositoryRegistrationListRequest, "search" | "state">,
): boolean {
  return state.search.trim().length > 0 || state.state !== undefined;
}
