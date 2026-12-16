import type { DashboardMockupState } from "../common/dashboard-states";
import { MyCostDashboardPageSurface } from "./my-cost-dashboard";
import { MockupShell } from "../shell/mockup-template";

export function MyCostDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <MyCostDashboardPageSurface state={state} />
    </MockupShell>
  );
}
