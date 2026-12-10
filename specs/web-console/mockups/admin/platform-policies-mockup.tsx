import { MockupShell } from "../shell/mockup-template";
import { PlatformPoliciesPageSurface } from "./platform-policies";

/* Full-shell design-review wrapper around the page surface. */
export function PlatformPoliciesMockup(
  props: Parameters<typeof PlatformPoliciesPageSurface>[0],
) {
  return (
    <MockupShell activeSection="platform-policies" showAdministration>
      <PlatformPoliciesPageSurface {...props} />
    </MockupShell>
  );
}
