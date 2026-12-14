import { defineMessages } from "react-intl";

/**
 * Wording of the shared route permission gate states (WEB-AUTH-05,
 * `patterns/permission-gate.md`). `{area}` is the route's localized area name,
 * for example "the Reliability dashboard" or "platform policies".
 */
export const permissionGateMessages = defineMessages({
  checking: {
    id: "app.permissionGate.checking",
    defaultMessage: "Checking access to {area}",
    description:
      "Accessible name of the spinner while the console checks whether the user can open a route. {area} is the protected area, for example 'the Reliability dashboard'.",
  },
  failedTitle: {
    id: "app.permissionGate.failed.title",
    defaultMessage: "Couldn't check your access",
    description:
      "Heading shown when the session request or the route's access check failed.",
  },
  failedBody: {
    id: "app.permissionGate.failed.body",
    defaultMessage:
      "HyperShell couldn't confirm your access to {area}. Try again, or refresh the page if it keeps happening.",
    description:
      "Body shown when the access check failed. {area} is the protected area, for example 'platform policies'.",
  },
  tryAgain: {
    id: "app.permissionGate.failed.tryAgain",
    defaultMessage: "Try again",
    description: "Button that repeats the failed access check.",
  },
  signedOutTitle: {
    id: "app.permissionGate.signedOut.title",
    defaultMessage: "Log in to view {area}",
    description:
      "Heading shown when authentication is enabled and the user is not signed in. {area} is the protected area, for example 'the Usage dashboard'.",
  },
  logIn: {
    id: "app.permissionGate.signedOut.logIn",
    defaultMessage: "Log in",
    description:
      "Action that opens the HyperShell login and returns the user to the current page.",
  },
  noRoleTitle: {
    id: "app.permissionGate.noRole.title",
    defaultMessage: "You don't have access to {area}",
    description:
      "Heading shown when a signed-in user does not have the role a route needs. {area} is the protected area, for example 'platform service accounts'.",
  },
});
