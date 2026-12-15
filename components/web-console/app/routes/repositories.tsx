import { useEffect } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";

import {
  RepositoryRegistrationToastProvider,
  repositoryToastFromNavigationState,
  useRepositoryRegistrationToasts,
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

/**
 * Shows a toast handed over in navigation state after a delete on the detail
 * page (WEB-REPO-16), then clears the state so a refresh or Back does not
 * show it again.
 */
function NavigationToast() {
  const location = useLocation();
  const navigate = useNavigate();
  const pushToast = useRepositoryRegistrationToasts();
  const toast = repositoryToastFromNavigationState(location.state);
  useEffect(() => {
    if (toast) {
      pushToast(toast);
      void navigate(
        { hash: location.hash, search: location.search },
        { replace: true, state: null },
      );
    }
  }, [location.hash, location.search, navigate, pushToast, toast]);
  return null;
}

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
      <NavigationToast />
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
