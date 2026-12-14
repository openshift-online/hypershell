import type { Meta, StoryObj } from "@storybook/react-vite";
import { PageSection, Title } from "@patternfly/react-core";
import { useIntl } from "react-intl";
import { MemoryRouter } from "react-router";

import { routePaths } from "../../../shared/routes";
import { signInHref } from "../../lib/sign-in";
import { dashboardAccessMessages } from "../dashboard/dashboard-access-messages";
import {
  PermissionGate,
  type PermissionGateDecision,
  type PermissionGateState,
} from "./permission-gate";

const routeContentHeading = "Reliability dashboard";
const previewPath = "/dashboard/reliability";

function previewDecision(state: PermissionGateState): PermissionGateDecision {
  switch (state) {
    case "failed":
      return { isRetrying: false, onRetry: () => undefined, state };
    case "signed-out":
      return { signInHref: signInHref(previewPath), state };
    default:
      return { state };
  }
}

/**
 * The shared route permission gate (`patterns/permission-gate.md`,
 * WEB-AUTH-05) with the values of the Reliability dashboard, a route that
 * needs the dashboard-operator role and has a next-action link.
 */
function PermissionGatePreview({
  state,
}: Readonly<{ state: PermissionGateState }>) {
  const intl = useIntl();
  return (
    <MemoryRouter initialEntries={[previewPath]}>
      <PermissionGate
        content={{
          area: intl.formatMessage(dashboardAccessMessages.reliabilityArea),
          nextAction: {
            href: routePaths.dashboard,
            label: intl.formatMessage(
              dashboardAccessMessages.goToOperationalDashboard,
            ),
          },
          noRoleBody: intl.formatMessage(
            dashboardAccessMessages.operatorNoRoleBody,
          ),
          signedOutBody: intl.formatMessage(
            dashboardAccessMessages.operatorSignedOutBody,
          ),
        }}
        decision={previewDecision(state)}
      >
        <PageSection>
          <Title headingLevel="h1">{routeContentHeading}</Title>
        </PageSection>
      </PermissionGate>
    </MemoryRouter>
  );
}

const meta = {
  title: "Production/Shell/Permission gate",
  component: PermissionGatePreview,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PermissionGatePreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Checking: Story = { args: { state: "checking" } };

export const Allowed: Story = { args: { state: "allowed" } };

export const SignedOut: Story = { args: { state: "signed-out" } };

export const NoRole: Story = { args: { state: "no-role" } };

export const AccessCheckFailed: Story = { args: { state: "failed" } };
