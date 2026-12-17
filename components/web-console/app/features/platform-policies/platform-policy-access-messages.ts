import { defineMessages } from "react-intl";

/** Route permission gate values of the platform policy routes (WEB-PADM-01). */
export const platformPolicyAccessMessages = defineMessages({
  area: {
    id: "app.platformPolicies.access.area",
    defaultMessage: "platform policies",
    description:
      "Area name in the access gate sentences of the platform policy routes, as in 'You don't have access to platform policies'.",
  },
  signedOutBody: {
    id: "app.platformPolicies.access.signedOutBody",
    defaultMessage:
      "Platform policies are available to platform administrators.",
    description:
      "Shown to a signed-out user on a platform policy route, before the Log in action.",
  },
  noRoleBody: {
    id: "app.platformPolicies.access.noRoleBody",
    defaultMessage:
      "Ask a platform administrator for the platform-policy:admin role.",
    description:
      "Shown to a signed-in user without platform policy access on a platform policy route.",
  },
  goToGateways: {
    id: "app.platformPolicies.access.goToGateways",
    defaultMessage: "Go to gateways",
    description:
      "Link from the platform policy access gate to the gateway list.",
  },
});
