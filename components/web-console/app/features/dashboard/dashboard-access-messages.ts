import { defineMessages } from "react-intl";

/**
 * Route permission gate values of the dashboard routes (WEB-AUTH-05,
 * WEB-OPS-04, WEB-COST-02, WEB-USE-03, REL-DASH-04, ADO-DASH-01, OBS-GMD-07,
 * FR-002b, PLAT-INV-06). Area names complete the shared gate sentences, for
 * example "Checking access to {area}".
 */
export const dashboardAccessMessages = defineMessages({
  operationalArea: {
    id: "app.dashboardAccess.area.operational",
    defaultMessage: "the operational dashboard",
    description:
      "Area name in the access gate sentences of the operational dashboard, as in 'Log in to view the operational dashboard'.",
  },
  costArea: {
    id: "app.dashboardAccess.area.cost",
    defaultMessage: "the Cost dashboard",
    description:
      "Area name in the access gate sentences of the Cost dashboard, as in 'Log in to view the Cost dashboard'.",
  },
  usageArea: {
    id: "app.dashboardAccess.area.usage",
    defaultMessage: "the Usage dashboard",
    description:
      "Area name in the access gate sentences of the Usage dashboard, as in 'Log in to view the Usage dashboard'.",
  },
  reliabilityArea: {
    id: "app.dashboardAccess.area.reliability",
    defaultMessage: "the Reliability dashboard",
    description:
      "Area name in the access gate sentences of the Reliability dashboard, as in 'You don't have access to the Reliability dashboard'.",
  },
  adoptionArea: {
    id: "app.dashboardAccess.area.adoption",
    defaultMessage: "the Adoption dashboard",
    description:
      "Area name in the access gate sentences of the Adoption dashboard, as in 'You don't have access to the Adoption dashboard'.",
  },
  metricsArea: {
    id: "app.dashboardAccess.area.metrics",
    defaultMessage: "gateway metrics",
    description:
      "Area name in the access gate sentences of the gateway metrics page, as in 'You don't have access to gateway metrics'.",
  },
  provisioningArea: {
    id: "app.dashboardAccess.area.provisioning",
    defaultMessage: "the Provisioning dashboard",
    description:
      "Area name in the access gate sentences of the Provisioning dashboard, as in 'Checking access to the Provisioning dashboard'.",
  },
  inventoryArea: {
    id: "app.dashboardAccess.area.inventory",
    defaultMessage: "the Platform inventory dashboard",
    description:
      "Area name in the access gate sentences of the Platform inventory dashboard, as in 'Checking access to the Platform inventory dashboard'.",
  },
  signedInSignedOutBody: {
    id: "app.dashboardAccess.signedIn.signedOutBody",
    defaultMessage: "You need a HyperShell account to view this dashboard.",
    description:
      "Shown to a signed-out user on a dashboard that every signed-in user can open.",
  },
  operatorSignedOutBody: {
    id: "app.dashboardAccess.operator.signedOutBody",
    defaultMessage:
      "This dashboard is available to platform administrators and dashboard viewers.",
    description:
      "Shown to a signed-out user on a dashboard that needs the dashboard:viewer or platform:admin role.",
  },
  operatorNoRoleBody: {
    id: "app.dashboardAccess.operator.noRoleBody",
    defaultMessage:
      "It's available to platform administrators and dashboard viewers. Ask a platform administrator for the dashboard:viewer role.",
    description:
      "Shown to a signed-in user without the dashboard:viewer or platform:admin role on a dashboard that needs one of them.",
  },
  metricsNoRoleBody: {
    id: "app.dashboardAccess.metrics.noRoleBody",
    defaultMessage:
      "They're available to platform administrators and dashboard viewers. Ask a platform administrator for the dashboard:viewer role.",
    description:
      "Shown to a signed-in user without the dashboard:viewer or platform:admin role on the gateway metrics page.",
  },
  goToOperationalDashboard: {
    id: "app.dashboardAccess.operator.goToOperationalDashboard",
    defaultMessage: "Go to the operational dashboard",
    description:
      "Link from a dashboard the user can't open to the operational dashboard, which every signed-in user can open.",
  },
});
