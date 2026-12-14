import type { RepositoryRegistrationListRequest } from "../../application/repository-registrations/repository-registration-types";

const root = "repository-registrations";

/**
 * Query keys of the repository registrations area (WEB-REPO-08). Keys include
 * the registration ID and every request parameter, and never a challenge or
 * other guidance data (WEB-REPO-09).
 */
export const repositoryRegistrationQueryKeys = {
  all: () => [root] as const,
  detail: (repositoryId: string) => [root, "detail", repositoryId] as const,
  list: (request: RepositoryRegistrationListRequest) =>
    [root, "list", request] as const,
  lists: () => [root, "list"] as const,
};
