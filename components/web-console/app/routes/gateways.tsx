import { GatewaysPage } from "@openshift-online/hypershell-gateway-management-ui";
import { useLocation, useNavigate, useSearchParams } from "react-router";

import {
  parseGatewayListState,
  serializeGatewayListState,
} from "../features/gateways/gateway-list-state";
import { createPageMeta } from "../lib/page-meta";
import { urlStateNavigateOptions } from "../lib/url-state";

export const meta = createPageMeta(
  "app.nav.gateways",
  "app.page.gateways.description",
);

export default function GatewaysRoute() {
  const location = useLocation();
  const navigate = useNavigate();
  const [searchParameters, setSearchParameters] = useSearchParams();
  const collectionState = parseGatewayListState(searchParameters);
  const deletedGatewayName =
    typeof (location.state as { deletedGatewayName?: unknown } | null)
      ?.deletedGatewayName === "string"
      ? (location.state as { deletedGatewayName: string }).deletedGatewayName
      : undefined;

  return (
    <GatewaysPage
      collectionState={collectionState}
      deletedGatewayName={deletedGatewayName}
      onDismissDeletedGateway={() => {
        void navigate(`${location.pathname}${location.search}`, {
          replace: true,
          state: null,
        });
      }}
      onCollectionStateChange={(state, reason) => {
        // A search or filter change replaces the history entry; a sort, page,
        // or page-size change adds one (WEB-DATA-05). Foreign parameters stay.
        setSearchParameters(
          (previous) => serializeGatewayListState(state, previous),
          urlStateNavigateOptions(reason),
        );
      }}
    />
  );
}
