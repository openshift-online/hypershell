import { useIntl } from "react-intl";

import { routePaths } from "../../../shared/routes";
import {
  PermissionGate,
  type PermissionGateDecision,
} from "../shell/permission-gate";
import {
  anySignedInUser,
  useSessionGateDecision,
} from "../shell/session-permission-gate";
import { platformPolicyAccessMessages as messages } from "./platform-policy-access-messages";
import { usePlatformPolicyAccess } from "./use-platform-policy-access";

/**
 * Renders admin policy routes only for an authorized caller (WEB-PADM-01).
 * The shared route permission gate (WEB-AUTH-05) checks the session first;
 * for a signed-in user, or in no-auth development mode, the policy access
 * check decides: a denial is No role, and any other failure is Access check
 * failed, whose Try again repeats the check. The API server remains the
 * authorization boundary.
 */
export function RequirePlatformPolicyAdmin({
  children,
}: Readonly<{ children: React.ReactNode }>): React.ReactNode {
  const intl = useIntl();
  const sessionDecision = useSessionGateDecision(anySignedInUser);
  const access = usePlatformPolicyAccess();

  let decision: PermissionGateDecision = sessionDecision;
  if (sessionDecision.state === "allowed") {
    if (access.isAuthorized) {
      decision = { state: "allowed" };
    } else if (access.isDenied) {
      decision = { state: "no-role" };
    } else if (access.isError) {
      decision = {
        isRetrying: access.isFetching,
        onRetry: () => {
          void access.refetch();
        },
        state: "failed",
      };
    } else {
      decision = { state: "checking" };
    }
  }

  return (
    <PermissionGate
      content={{
        area: intl.formatMessage(messages.area),
        nextAction: {
          href: routePaths.gatewayList,
          label: intl.formatMessage(messages.goToGateways),
        },
        noRoleBody: intl.formatMessage(messages.noRoleBody),
        signedOutBody: intl.formatMessage(messages.signedOutBody),
      }}
      decision={decision}
    >
      {children}
    </PermissionGate>
  );
}
