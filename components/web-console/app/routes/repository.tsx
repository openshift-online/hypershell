import { useParams } from "react-router";

import { RepositoryRegistrationDetailPage } from "../features/repository-registrations/repository-registration-detail-page";
import { RequireRepositoryRegistrationAccess } from "../features/repository-registrations/require-repository-registration-access";
import { createPageMeta } from "../lib/page-meta";
import { routePaths } from "../../shared/routes";

export const meta = createPageMeta(
  "app.repositories.page.detailTitle",
  "app.repositories.page.detailDescription",
);

function RepositoryRouteContent() {
  const { repositoryId = "" } = useParams();
  return (
    <RepositoryRegistrationDetailPage
      collectionHref={routePaths.repositories}
      gatewaysHref={routePaths.gatewayList}
      repositoryId={repositoryId}
    />
  );
}

export default function RepositoryRoute() {
  return (
    <RequireRepositoryRegistrationAccess gatewaysHref={routePaths.gatewayList}>
      <RepositoryRouteContent />
    </RequireRepositoryRegistrationAccess>
  );
}
