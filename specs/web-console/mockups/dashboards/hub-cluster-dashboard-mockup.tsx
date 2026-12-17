import type { DashboardMockupState } from "../common/dashboard-states";
import { MockupShell } from "../shell/mockup-template";
import { HubClusterDashboardPageSurface } from "./hub-cluster-dashboard";

export function HubClusterDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <HubClusterDashboardPageSurface state={state} />
    </MockupShell>
  );
}
