import { useEffect } from "react";
import { useSearchParams } from "react-router";

import {
  RepositoryRegistrationNavigationToast,
  RepositoryRegistrationToastProvider,
} from "../features/repository-registrations/repository-registration-toasts";
import { RepositoryRegistrationsPage } from "../features/repository-registrations/repository-registrations-page";
import {
  hasInvalidRepositoryRegistrationListState,
  parseRepositoryRegistrationListState,
  writeRepositoryRegistrationListState,
} from "../features/repository-registrations/repository-registration-url-state";
import { RequireRepositoryRegistrationAccess } from "../features/repository-registrations/require-repository-registration-access";
import { createPageMeta } from "../lib/page-meta";
import { repositoryDetailPath, routePaths } from "../../shared/routes";

export const meta = createPageMeta(
  "app.repositories.page.title",
  "app.repositories.page.description",
);

function RepositoriesRouteContent() {
  const [searchParams, setSearchParams] = useSearchParams();
  const listState = parseRepositoryRegistrationListState(searchParams);
  const isInvalid = hasInvalidRepositoryRegistrationListState(searchParams);

  // An invalid or default-valued parameter is replaced by its normalized
  // value without a new history entry (WEB-REPO-02).
  useEffect(() => {
    if (isInvalid) {
      setSearchParams(
        (previous) =>
          writeRepositoryRegistrationListState(
            previous,
            parseRepositoryRegistrationListState(previous),
          ),
        { replace: true },
      );
    }
  }, [isInvalid, setSearchParams]);

  return (
    <RepositoryRegistrationToastProvider>
      <RepositoryRegistrationNavigationToast />
      <RepositoryRegistrationsPage
        detailHref={repositoryDetailPath}
        listState={listState}
        onListStateChange={(next, options) => {
          setSearchParams(
            (previous) => writeRepositoryRegistrationListState(previous, next),
            { replace: options.replace },
          );
        }}
      />
    </RepositoryRegistrationToastProvider>
  );
}

export default function RepositoriesRoute() {
  return (
    <RequireRepositoryRegistrationAccess gatewaysHref={routePaths.gatewayList}>
      <RepositoriesRouteContent />
    </RequireRepositoryRegistrationAccess>
  );
}
