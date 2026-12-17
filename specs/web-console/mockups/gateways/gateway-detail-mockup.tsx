import "@patternfly/react-core/dist/styles/base.css";

import { IntlProvider } from "react-intl";

import type { PolicyEnforcementMode } from "../common/policy-rules";
import { MockupShell } from "../shell/mockup-template";
import {
  GatewayDetailContent,
  type GatewayDetailAttention,
  type GatewayDetailModal,
  type GatewayDetailTab,
} from "./gateway-detail";

/* Full-shell design-review wrapper for the gateway detail mockup. */
export function GatewayDetailMockup({
  activeTab,
  attention,
  isProvisioning,
  modal,
  policyDrawer,
  policyMode,
  workspaceFilter,
}: {
  activeTab?: GatewayDetailTab;
  attention?: GatewayDetailAttention;
  isProvisioning?: boolean;
  modal?: GatewayDetailModal;
  policyDrawer?: string;
  policyMode?: PolicyEnforcementMode;
  workspaceFilter?: string;
}) {
  return (
    <MockupShell activeSection="gateways">
      <IntlProvider locale="en">
        <GatewayDetailContent
          activeTab={activeTab}
          attention={attention}
          isProvisioning={isProvisioning}
          modal={modal}
          policyDrawer={policyDrawer}
          policyMode={policyMode}
          workspaceFilter={workspaceFilter}
        />
      </IntlProvider>
    </MockupShell>
  );
}
