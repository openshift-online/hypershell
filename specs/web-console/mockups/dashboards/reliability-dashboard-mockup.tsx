import type { DashboardMockupState } from "../common/dashboard-states";
import { ReliabilityDashboardPageSurface } from "./reliability-dashboard";
import { MockupShell } from "../shell/mockup-template";

export function ReliabilityDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell>
      <ReliabilityDashboardPageSurface state={state} />
    </MockupShell>
  );
}
