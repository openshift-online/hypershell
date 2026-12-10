import { Breadcrumb, BreadcrumbItem } from "@patternfly/react-core";

import { MockupShell } from "../shell/mockup-template";
import { PlatformPolicyFormPageSurface } from "./platform-policy-form";

/* Full-shell design-review wrapper around the page surface. */
export function PlatformPolicyFormMockup(
  props: Parameters<typeof PlatformPolicyFormPageSurface>[0],
) {
  return (
    <MockupShell
      activeSection="platform-policies"
      breadcrumb={
        <Breadcrumb>
          <BreadcrumbItem to="/admin/platform-policies">
            Platform policies
          </BreadcrumbItem>
          <BreadcrumbItem isActive>Create platform policy</BreadcrumbItem>
        </Breadcrumb>
      }
      showAdministration
    >
      <PlatformPolicyFormPageSurface {...props} />
    </MockupShell>
  );
}
