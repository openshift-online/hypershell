import type { DashboardMockupState } from "../common/dashboard-states";
import { AdoptionDashboardPageSurface } from "./adoption-dashboard";
import { MockupShell } from "../shell/mockup-template";

export function AdoptionDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <AdoptionDashboardPageSurface state={state} />
    </MockupShell>
  );
}
