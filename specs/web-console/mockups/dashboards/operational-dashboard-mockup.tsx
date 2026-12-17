import type { DashboardMockupState } from "../common/dashboard-states";
import { MockupShell } from "../shell/mockup-template";
import { OperationalDashboardPageSurface } from "./operational-dashboard";

export function OperationalDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <OperationalDashboardPageSurface state={state} />
    </MockupShell>
  );
}
