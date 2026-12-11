import { useIntl } from "react-intl";

import { hasPlatformServiceAccountAccess } from "../../lib/session-roles";
import { SessionPermissionGate } from "../shell/session-permission-gate";
import { platformServiceAccountsMessages as messages } from "./platform-service-accounts-messages";

/**
 * Renders platform service account routes only for a session that opens the
 * area: a signed-in user with `gateway:creator` or `platform:admin`, or no-auth
 * development mode (WEB-PSA-01). Every other decision shows a state of the
 * shared route permission gate (WEB-AUTH-05) in place of account data, and no
 * account request is made. The API server remains the authorization boundary.
 */
export function RequirePlatformServiceAccountAccess({
  children,
  gatewaysHref,
}: Readonly<{ children: React.ReactNode; gatewaysHref: string }>) {
  const intl = useIntl();
  return (
    <SessionPermissionGate
      allows={hasPlatformServiceAccountAccess}
      content={{
        area: intl.formatMessage(messages.accessArea),
        nextAction: {
          href: gatewaysHref,
          label: intl.formatMessage(messages.accessGatewaysLink),
        },
        noRoleBody: intl.formatMessage(messages.accessNoRoleBody),
        signedOutBody: intl.formatMessage(messages.accessSignedOutBody),
      }}
    >
      {children}
    </SessionPermissionGate>
  );
}
