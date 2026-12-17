import type { DashboardMockupState } from "../common/dashboard-states";
import { CostDashboardPageSurface } from "./cost-dashboard";
import { MockupShell } from "../shell/mockup-template";

export function CostDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <CostDashboardPageSurface state={state} />
    </MockupShell>
  );
}
