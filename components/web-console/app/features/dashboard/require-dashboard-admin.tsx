import { useIntl, type MessageDescriptor } from "react-intl";
import { Navigate } from "react-router";

import { routePaths } from "../../../shared/routes";
import { hasDashboardViewerRole } from "../../lib/session-roles";
import { PermissionGate } from "../shell/permission-gate";
import {
  anySignedInUser,
  SessionPermissionGate,
  useSessionGateDecision,
} from "../shell/session-permission-gate";
import { dashboardAccessMessages as messages } from "./dashboard-access-messages";

const dashboardAreas = {
  adoption: messages.adoptionArea,
  cost: messages.costArea,
  inventory: messages.inventoryArea,
  metrics: messages.metricsArea,
  operational: messages.operationalArea,
  provisioning: messages.provisioningArea,
  reliability: messages.reliabilityArea,
  usage: messages.usageArea,
} as const satisfies Record<string, MessageDescriptor>;

/** Dashboards that every signed-in user can open (WEB-OPS-04). */
export type SignedInDashboard = "cost" | "operational" | "usage";

/** Dashboards that need the dashboard-operator rule (WEB-OPS-04). */
export type OperatorDashboard =
  | "adoption"
  | "metrics"
  | "operational"
  | "reliability";

/** Dashboards that redirect instead of showing Signed out or No role. */
export type RedirectingDashboard = "inventory" | "provisioning";

/**
 * Gates a dashboard that every signed-in user can open: the operational, Cost,
 * and Usage dashboards (WEB-OPS-04, WEB-COST-02, WEB-USE-03). It has no No
 * role state.
 */
export function RequireAuthenticatedDashboard({
  children,
  dashboard,
}: Readonly<{
  children: React.ReactNode;
  dashboard: SignedInDashboard;
}>) {
  const intl = useIntl();
  return (
    <SessionPermissionGate
      allows={anySignedInUser}
      content={{
        area: intl.formatMessage(dashboardAreas[dashboard]),
        signedOutBody: intl.formatMessage(messages.signedInSignedOutBody),
      }}
    >
      {children}
    </SessionPermissionGate>
  );
}

/**
 * Gates a dashboard that needs the dashboard-operator rule, `dashboard:viewer`
 * or `platform:admin` (WEB-OPS-04, REL-DASH-04, ADO-DASH-01, OBS-GMD-07). The
 * No role state links to the operational dashboard, except for the operational
 * dashboard itself on the dashboard host, the only page on that host.
 */
export function RequireDashboardAdmin({
  children,
  dashboard,
}: Readonly<{
  children: React.ReactNode;
  dashboard: OperatorDashboard;
}>) {
  const intl = useIntl();
  return (
    <SessionPermissionGate
      allows={hasDashboardViewerRole}
      content={{
        area: intl.formatMessage(dashboardAreas[dashboard]),
        noRoleBody: intl.formatMessage(
          dashboard === "metrics"
            ? messages.metricsNoRoleBody
            : messages.operatorNoRoleBody,
        ),
        signedOutBody: intl.formatMessage(messages.operatorSignedOutBody),
        ...(dashboard === "operational"
          ? {}
          : {
              nextAction: {
                href: routePaths.dashboard,
                label: intl.formatMessage(messages.goToOperationalDashboard),
              },
            }),
      }}
    >
      {children}
    </SessionPermissionGate>
  );
}

/**
 * Gates the Provisioning and Platform inventory dashboards. They redirect a
 * signed-out user, or a user without the dashboard-operator role, to the
 * operational dashboard instead of showing the Signed out or No role state: an
 * approved `permission-gate` exception (FR-002a, PLAT-INV-06). Checking and
 * Access check failed use the shared gate (FR-002b), and the route content,
 * with its metrics query, mounts only once the user is allowed.
 */
export function RedirectUnlessDashboardOperator({
  children,
  dashboard,
}: Readonly<{
  children: React.ReactNode;
  dashboard: RedirectingDashboard;
}>) {
  const intl = useIntl();
  const decision = useSessionGateDecision(hasDashboardViewerRole);
  if (decision.state === "signed-out" || decision.state === "no-role") {
    return <Navigate replace to={routePaths.dashboard} />;
  }
  return (
    <PermissionGate
      content={{
        area: intl.formatMessage(dashboardAreas[dashboard]),
        signedOutBody: intl.formatMessage(messages.operatorSignedOutBody),
      }}
      decision={decision}
    >
      {children}
    </PermissionGate>
  );
}
