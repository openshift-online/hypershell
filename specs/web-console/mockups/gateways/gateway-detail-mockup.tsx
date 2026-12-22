import "@patternfly/react-core/dist/styles/base.css";

import {
  Alert,
  AlertActionLink,
  Breadcrumb,
  BreadcrumbItem,
  Bullseye,
  Button,
  PageSection,
  Spinner,
  Stack,
  StackItem,
} from "@patternfly/react-core";
import { IntlProvider } from "react-intl";

import type { PolicyEnforcementMode } from "../common/policy-rules";
import { MockupShell } from "../shell/mockup-template";
import {
  GatewayDetailContent,
  type GatewayDetailAttention,
  type GatewayDetailModal,
  type GatewayDetailTab,
} from "./gateway-detail";

/*
 * Page-level states of the gateway detail page (WEB-GLIS-30). Without the
 * gateway record the page shows only the load state: no heading, tabs, or
 * actions.
 */
export type GatewayDetailState =
  "loaded" | "loading" | "not-found" | "denied" | "error";

const loadFailureCopy = {
  denied: {
    body:
      "You do not have permission to do this. Ask a platform admin for help.",
    title: "You can't view this gateway",
  },
  error: {
    body: "The gateway couldn't be loaded. Try again.",
    title: "Couldn't load the gateway",
  },
  "not-found": {
    body:
      "The gateway may have been deleted, or you may no longer have access to it.",
    title: "Gateway not found",
  },
} as const;

/*
 * A labelled spinner while the gateway loads; otherwise an inline danger
 * alert and a link back to the gateway list, because the gateway name is
 * unknown. Only the recoverable error offers Retry.
 */
function GatewayDetailLoadState({
  state,
}: {
  state: Exclude<GatewayDetailState, "loaded">;
}) {
  if (state === "loading") {
    return (
      <Bullseye>
        <Spinner aria-label="Loading the gateway" size="xl" />
      </Bullseye>
    );
  }

  const copy = loadFailureCopy[state];
  return (
    <Stack hasGutter>
      <StackItem>
        <Alert
          actionLinks={
            state === "error" ? (
              <AlertActionLink onClick={() => undefined}>Retry</AlertActionLink>
            ) : undefined
          }
          isInline
          role="alert"
          title={copy.title}
          variant="danger"
        >
          {copy.body}
        </Alert>
      </StackItem>
      <StackItem>
        <Button component="a" href="/gateways" isInline variant="link">
          Go to gateways
        </Button>
      </StackItem>
    </Stack>
  );
}

/* Full-shell design-review wrapper for the gateway detail mockup. */
export function GatewayDetailMockup({
  activeTab,
  attention,
  isProvisioning,
  modal,
  policyDrawer,
  policyMode,
  state = "loaded",
  workspaceFilter,
}: {
  activeTab?: GatewayDetailTab;
  attention?: GatewayDetailAttention;
  isProvisioning?: boolean;
  modal?: GatewayDetailModal;
  policyDrawer?: string;
  policyMode?: PolicyEnforcementMode;
  state?: GatewayDetailState;
  workspaceFilter?: string;
}) {
  return (
    <MockupShell
      activeSection="gateways"
      breadcrumb={
        <Breadcrumb>
          <BreadcrumbItem to="/gateways">OpenShell gateways</BreadcrumbItem>
          <BreadcrumbItem isActive>
            {state === "loaded" ? "payments-gateway" : "Gateway"}
          </BreadcrumbItem>
        </Breadcrumb>
      }
    >
      <IntlProvider locale="en">
        {state === "loaded" ? (
          <GatewayDetailContent
            activeTab={activeTab}
            attention={attention}
            isProvisioning={isProvisioning}
            modal={modal}
            policyDrawer={policyDrawer}
            policyMode={policyMode}
            workspaceFilter={workspaceFilter}
          />
        ) : (
          <PageSection
            data-page-region="body"
            hasBodyWrapper={false}
            isFilled
            variant="secondary"
          >
            <GatewayDetailLoadState state={state} />
          </PageSection>
        )}
      </IntlProvider>
    </MockupShell>
  );
}
