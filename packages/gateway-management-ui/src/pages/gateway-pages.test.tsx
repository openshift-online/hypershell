import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { afterEach, beforeEach, vi } from "vitest";

import { GatewayOperationError } from "../application/gateway-types";
import { GatewayUiProvider } from "../gateway-ui-provider";
import type { GatewayConnection } from "../gateways/gateway-connections";
import { detailTabPanelClassName } from "../shared/detail-tab-panel";
import { GatewayPage, GatewaysPage, toGatewayDetailTab } from "./gateway-pages";

const previewGateway: GatewayConnection = {
  clusterId: "cluster-east",
  clusterName: "local-kind",
  consoleUrl: "https://console.example.test",
  createdAt: "2026-08-10T14:30:00Z",
  endpoint: "https://gateway.example.test:443",
  gatewayVersion: "0.0.109",
  id: "openshell-gateway-test",
  name: "openshell-gateway-test",
  oidcAudience: "openshell-cli",
  oidcClientId: "openshell-cli",
  oidcIssuer: "https://issuer.example.test/realms/openshell",
  phase: "Running",
  status: "Ready",
};
const previewGateways = [previewGateway] as const;

const completedProvisioningConditions = [
  {
    conditionStatus: "Complete" as const,
    message: "",
    type: "EnvironmentReady",
  },
  {
    conditionStatus: "Complete" as const,
    message: "",
    type: "GatewayHealthy",
  },
];

const {
  deleteGatewayMock,
  getGatewayPlacementMock,
  getGatewayPlacementsMock,
  listGatewaysMock,
  navigateMock,
  renameGatewayMock,
} = vi.hoisted(() => ({
  deleteGatewayMock: vi.fn(),
  getGatewayPlacementMock: vi.fn(),
  getGatewayPlacementsMock: vi.fn(),
  listGatewaysMock: vi.fn(),
  navigateMock: vi.fn(),
  renameGatewayMock: vi.fn(),
}));

const gatewayOperations = {
  changeGatewayAccessRole: vi.fn(),
  createOpenShellGatewayServiceAccount: vi.fn(),
  grantGatewayAccess: vi.fn(),
  listGatewayAccess: vi.fn(),
  revokeGatewayAccess: vi.fn(),
  searchGatewayDirectory: vi.fn(),
  deleteOpenShellGatewayServiceAccount: vi.fn(),
  findGatewayPlacements: vi.fn(),
  findGrantablePlatformServiceAccounts: vi.fn(),
  lookupGatewayAccessServiceAccount: vi.fn(),
  getPlatformServiceAccountSubject: vi.fn(),
  getGateway: vi.fn(),
  getGatewayPlacement: getGatewayPlacementMock,
  getGatewayPlacements: getGatewayPlacementsMock,
  getOpenShellGatewayServiceAccount: vi.fn(),
  listGateways: listGatewaysMock,
  listOpenShellGatewayServiceAccounts: vi.fn(),
  provisionGateway: vi.fn(),
  removeGateway: deleteGatewayMock,
  renameGateway: renameGatewayMock,
  revokeOpenShellGatewayServiceAccount: vi.fn(),
  updateOpenShellGatewayServiceAccountRole: vi.fn(),
};

const navigation = {
  collectionHref: "/",
  createHref: "/gateways/new",
  detailHref: (gatewayId: string) => `/gateways/${gatewayId}`,
  navigate: navigateMock,
  platformServiceAccountDetailHref: (id: string) =>
    `/platform-service-accounts/${id}`,
  platformServiceAccountsHref: "/platform-service-accounts",
};

function gatewayResponse(id: string, name: string) {
  return {
    clusterId: "cluster-east",
    createdAt: "2026-08-10T14:30:00Z",
    externalDns: "gateway.example.com",
    gatewayVersion: "0.0.109",
    id,
    name,
    namespace: "openshell",
    phase: "Running",
    status: "Ready",
  };
}

const serviceAccountCreateResult = {
  credential: {
    accessTokenLifetimeSeconds: 300,
    audience: "gateway-client",
    clientId: "service-client",
    clientSecret: "one-time-client-secret",
    gatewayEndpoint: "gateway.example.test:443",
    gatewayName: "Team gateway",
    issuer: "https://issuer.example.test/realms/openshell",
    tokenEndpoint:
      "https://issuer.example.test/realms/openshell/protocol/openid-connect/token",
  },
  serviceAccount: {
    clientId: "service-client",
    createdAt: "2026-08-21T12:00:00Z",
    createdByUserId: "user-1",
    expiresAt: "2026-11-19T12:00:00Z",
    gatewayId: "gateway-1",
    id: "account-1",
    name: "release-bot",
    role: "openshell-user" as const,
    status: "ready" as const,
    subject: "service-subject",
    updatedAt: "2026-08-21T12:00:00Z",
    workspaces: [],
  },
};

function mockServiceAccountCollection() {
  gatewayOperations.listOpenShellGatewayServiceAccounts.mockResolvedValue({
    capabilities: {
      allowedRoles: ["openshell-user"],
      canCreate: true,
      canManageAll: false,
      expirationPolicy: {
        defaultSeconds: 7_776_000,
        maximumSeconds: 31_536_000,
        minimumSeconds: 3_600,
      },
    },
    items: [],
    page: 1,
    size: 20,
    total: 0,
    workspaceVisibility: { status: "available" },
  });
}

function renderPage(
  Page: () => React.ReactNode,
  currentUser?: { isPlatformAdmin?: boolean; username?: string },
  intlOptions: { locale?: string; timeZone?: string } = {},
) {
  const { locale = "en", timeZone = "UTC" } = intlOptions;
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  // A fixed time zone keeps date assertions stable on every machine.
  return render(
    <IntlProvider locale={locale} timeZone={timeZone}>
      <QueryClientProvider client={queryClient}>
        <GatewayUiProvider
          currentUser={currentUser}
          gateways={gatewayOperations}
          navigation={navigation}
        >
          <Page />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

/** The header's sort state; a header without `aria-sort` is not sorted. */
function columnSortState(name: string): string {
  return (
    screen.getByRole("columnheader", { name }).getAttribute("aria-sort") ??
    "none"
  );
}

/** The text of each body cell in the named column, in row order. */
function columnText(label: string): (string | null)[] {
  return Array.from(
    document.querySelectorAll(`td[data-label="${label}"]`),
    (cell) => cell.textContent,
  );
}

// Gateways with multi-digit, zero and omitted service counts (WEB-GLIS-02.12).
const servicesSortGateways: GatewayConnection[] = [
  { ...previewGateway, exposedServiceCount: 0, id: "gw-zero", name: "gw-zero" },
  { ...previewGateway, exposedServiceCount: 2, id: "gw-two", name: "gw-two" },
  { ...previewGateway, exposedServiceCount: 10, id: "gw-ten", name: "gw-ten" },
  { ...previewGateway, id: "gw-none", name: "gw-none" },
];

// An empty service-account list offers Create both in the toolbar and in the
// empty state (WEB-GLIS-31); the toolbar action comes first.
async function findToolbarServiceAccountCreate() {
  const [toolbarCreate] = await screen.findAllByRole("button", {
    name: "Create gateway service account",
  });
  if (!toolbarCreate) {
    throw new Error("The Create gateway service account action is missing.");
  }
  return toolbarCreate;
}

function openConnectionTab() {
  fireEvent.click(screen.getByRole("tab", { name: "Connection" }));
}

function getConnectionStepToggle(title: string) {
  const escapedTitle = title.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return screen.getByRole("button", {
    name: new RegExp(`^\\d+${escapedTitle}(?:One-time)?$`, "u"),
  });
}

function expandConnectionStep(title: string) {
  fireEvent.click(getConnectionStepToggle(title));
}

// Some ICU versions put a narrow no-break space before the day period.
function normalizeSpaces(value: string | null | undefined) {
  return value?.replace(/\s/gu, " ");
}

// A small-ICU runtime has no data for most locales and falls back to English.
function hasLocaleData(locale: string) {
  return Intl.DateTimeFormat.supportedLocalesOf([locale]).length > 0;
}

function createdCell(gatewayName: string) {
  return screen
    .getByRole("row", { name: new RegExp(gatewayName, "u") })
    .querySelector("[data-label='Created']");
}

function descriptionValue(term: string): string | null | undefined {
  const termElement = Array.from(document.querySelectorAll("dt")).find(
    (element) => element.textContent === term,
  );
  return termElement?.nextElementSibling?.textContent;
}

describe("gateway shell pages", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  beforeEach(() => {
    vi.clearAllMocks();
    deleteGatewayMock.mockResolvedValue(undefined);
    getGatewayPlacementMock.mockResolvedValue({
      id: "cluster-east",
      name: "Cluster East",
      status: "Ready",
    });
    getGatewayPlacementsMock.mockResolvedValue([
      {
        id: "cluster-east",
        name: "Cluster East",
        status: "Ready",
      },
    ]);
    navigateMock.mockResolvedValue(undefined);
  });

  // Verifies: WEB-GLIS-33.03
  it("mounts the services panel only in its gateway tab", () => {
    const gateway = {
      ...previewGateway,
      canManageServices: true,
      namespace: "demo",
    };
    const panel = "Service from this gateway";
    renderPage(
      () => (
        <GatewayPage
          gatewayId={gateway.id}
          gateway={gateway}
          services={panel}
        />
      ),
      { isPlatformAdmin: false },
    );
    expect(screen.queryByText(panel)).toBeNull();
    const tabs = screen.getAllByRole("tab");
    const connection = screen.getByRole("tab", { name: "Connection" });
    const services = screen.getByRole("tab", { name: "Services" });
    expect(tabs[tabs.indexOf(connection) + 1]).toBe(services);
    fireEvent.click(services);
    expect(screen.getByText(panel)).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "Details" }));
    expect(screen.queryByText(panel)).toBeNull();
  });

  // Verifies: WEB-GLIS-07.06
  it("spaces each tab panel once below the tab bar", () => {
    mockServiceAccountCollection();
    const gateway = {
      ...previewGateway,
      canManageServices: true,
      namespace: "demo",
    };
    renderPage(
      () => (
        <GatewayPage
          gatewayId={gateway.id}
          gateway={gateway}
          services="Service from this gateway"
        />
      ),
      { isPlatformAdmin: false },
    );
    const tabs = [
      "Details",
      "Connection",
      "Services",
      // A loading sub-collection tab keeps the same spacing.
      "Gateway service accounts",
    ];
    for (const name of tabs) {
      fireEvent.click(screen.getByRole("tab", { name }));
      // The medium top spacer is on the panel's single root element, with no
      // inline padding (patterns/detail-tab-section.md).
      const content = screen.getByRole("tabpanel").children;
      expect(content).toHaveLength(1);
      expect(content[0]?.classList.contains(detailTabPanelClassName)).toBe(
        true,
      );
    }
  });
  // Verifies: WEB-GLIS-33.03
  it.each([false, true])(
    "gates service deep links without a gateway role (platform admin %s)",
    (isPlatformAdmin) => {
      const gateway = {
        ...previewGateway,
        namespace: "demo",
        canManageServices: false,
      };
      const panel = "Restricted service";
      renderPage(
        () => (
          <GatewayPage
            gatewayId={gateway.id}
            gateway={gateway}
            activeTab={toGatewayDetailTab("services")}
            services={panel}
            servicesDenied="Service permission required"
          />
        ),
        { isPlatformAdmin },
      );
      expect(screen.queryByRole("tab", { name: "Services" })).toBeNull();
      expect(screen.queryByText(panel)).toBeNull();
      expect(screen.getByText("Service permission required")).toBeTruthy();
    },
  );
  // Verifies: WEB-GLIS-07.04
  it("states the page purpose under the gateway name", () => {
    renderPage(() => (
      <GatewayPage
        gatewayId="gateway-1"
        gateway={{
          clusterId: "cluster-east",
          id: "gateway-1",
          name: "team-a",
          namespace: "openshell",
          phase: "Running",
          status: "Ready",
        }}
      />
    ));

    const heading = screen.getByRole("heading", { level: 1, name: "team-a" });
    const purpose = screen.getByText(
      "Connect to this gateway, manage who can use it, and review its configuration and policies.",
    );
    expect(purpose.tagName).toBe("P");
    const header = heading.closest('[data-page-region="header"]');
    expect(header?.contains(purpose)).toBe(true);
    expect(purpose.textContent).not.toContain("team-a");
    expect(purpose.textContent).not.toContain("Ready");
  });
  // Verifies: OSG-HLTH-06.02
  it("renders gateway details with the shared connection actions", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gatewayId="gateway-1"
        gateway={{
          clusterId: "cluster-east",
          createdBy: "kim-developer",
          consoleUrl: "https://console.example.test",
          externalDns: "gateway.example.com",
          gatewayVersion: "0.0.109",
          id: "gateway-1",
          name: "Team gateway",
          namespace: "openshell",
          oidcAudience: "openshell-cli",
          oidcClientId: "openshell-cli",
          oidcIssuer: "https://issuer.example.test/realms/openshell",
          phase: "Running",
          status: "Ready",
        }}
      />
    ));

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Team gateway",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Connect with the CLI" })).toBe(
      null,
    );
    expect(
      screen.getByRole("tab", { name: "Details", selected: true }),
    ).toBeTruthy();
    await user.click(screen.getByRole("tab", { name: "Connection" }));
    expect(
      screen.getByRole("tab", { name: "Connection", selected: true }),
    ).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Copy all commands" }));
    expect(await navigator.clipboard.readText()).toContain(
      "openshell gateway add",
    );

    // Operational configuration lives behind the Details tab.
    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(
      screen.getByDisplayValue("https://gateway.example.com:443"),
    ).toBeTruthy();
    expect(screen.getByText("Cluster", { exact: true })).toBeTruthy();
    expect(screen.getByText("Created by", { exact: true })).toBeTruthy();
    expect(screen.getByText("kim-developer")).toBeTruthy();
    expect(await screen.findByText("Cluster East")).toBeTruthy();
    renameGatewayMock.mockResolvedValue(
      gatewayResponse("gateway-1", "Renamed team gateway"),
    );
    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(screen.getByRole("menuitem", { name: "Rename gateway" }));
    const renameDialog = screen.getByRole("dialog", {
      name: "Rename Team gateway",
    });
    const nameInput = within(renameDialog).getByRole("textbox", {
      name: "Gateway name",
    });
    await user.clear(nameInput);
    await user.type(nameInput, " Renamed team gateway ");
    await user.click(
      within(renameDialog).getByRole("button", { name: "Rename gateway" }),
    );
    await waitFor(() => {
      expect(renameGatewayMock).toHaveBeenCalledWith(
        "gateway-1",
        "Renamed team gateway",
      );
    });
    expect(
      await screen.findByText("Gateway renamed to Renamed team gateway"),
    ).toBeTruthy();
    expect(
      screen.queryByRole("dialog", { name: "Rename Team gateway" }),
    ).toBeNull();

    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(screen.getByRole("menuitem", { name: "Delete gateway" }));
    let dialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete Team gateway?",
    });
    const title = dialog.querySelector(".pf-v6-c-modal-box__title");
    expect(title?.className).toContain("pf-m-warning");
    expect(
      title?.querySelector(".pf-v6-c-modal-box__title-icon svg"),
    ).toBeTruthy();
    expect(
      within(dialog).getByText(
        "Deleting Team gateway will permanently remove the gateway. This action cannot be undone.",
      ),
    ).toBeTruthy();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(deleteGatewayMock).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(screen.getByRole("menuitem", { name: "Delete gateway" }));
    dialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete Team gateway?",
    });
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));
    await waitFor(() => {
      expect(deleteGatewayMock).toHaveBeenCalledWith("gateway-1");
    });
    expect(
      screen.queryByRole("dialog", {
        name: "Warning alert:Permanently delete Team gateway?",
      }),
    ).toBeNull();
    // WEB-GLIS-32.02: the list shows the delete toast from navigation state.
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/", {
        state: { deletedGatewayName: "Team gateway" },
      });
    });
  });

  it("renders a connection command without OIDC flags when OIDC is not configured", () => {
    renderPage(() => (
      <GatewayPage
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));
    openConnectionTab();
    expandConnectionStep("Add this gateway");

    expect(
      screen.queryByRole("link", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeNull();
    const cliCmd = screen.getByText(/openshell gateway add/, {
      selector: "code",
    });
    expect(cliCmd).toBeTruthy();
    expect(cliCmd.textContent).not.toContain("--oidc-");
  });

  it("walks through the EnMaaS connection guide", () => {
    renderPage(() => (
      <GatewayPage
        gateway={{
          clusterId: "cluster-east",
          consoleUrl: "https://console.example.test",
          externalDns: "gateway.example.com",
          gatewayVersion: "0.0.109",
          id: "gateway-1",
          name: "Team gateway",
          namespace: "openshell",
          oidcAudience: "openshell-cli",
          oidcClientId: "openshell-cli",
          oidcIssuer: "https://issuer.example.test/realms/openshell",
          phase: "Running",
          status: "Ready",
        }}
        gatewayId="gateway-1"
      />
    ));
    openConnectionTab();

    for (const title of [
      "Install the OpenShell CLI",
      "Add this gateway",
      "Create the EnMaaS provider profile",
      "Import the EnMaaS provider profile",
      "Connect this gateway to EnMaaS",
      "Create a Claude sandbox",
      "Open Claude in the sandbox",
    ]) {
      expandConnectionStep(title);
    }

    expect(
      screen.getByText(/openshell sandbox connect enmaas-claude/u, {
        selector: "code",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(/openshell profile import -f enmaas\.yaml --global/u, {
        selector: "code",
      }),
    ).toBeTruthy();
  });

  it("reports gateway login as unavailable without an endpoint", () => {
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          externalDns: "",
        }}
        gatewayId="gateway-1"
      />
    ));
    openConnectionTab();
    expandConnectionStep("Add this gateway");

    expect(screen.getByText("Waiting for gateway provisioning")).toBeTruthy();
    expect(
      screen.queryByText(/openshell gateway add/u, { selector: "code" }),
    ).toBeNull();
  });

  // Verifies: OSG-HLTH-06.01
  it("withholds the connection command while the gateway is provisioning", () => {
    // The route address may already be published while the gateway is still
    // provisioning; the command must not surface until phase is Running.
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          phase: "Provisioning",
          status: "",
        }}
        gatewayId="gateway-1"
      />
    ));
    openConnectionTab();
    expandConnectionStep("Add this gateway");

    expect(screen.getByText("Waiting for gateway provisioning")).toBeTruthy();
    expect(
      screen.queryByText(/openshell gateway add/u, { selector: "code" }),
    ).toBeNull();
  });

  it("withholds the console button until the gateway is ready to connect", () => {
    // The console button gates on the same readiness signal as the connection
    // command, so while the gateway is still provisioning neither the enabled
    // link nor the disabled placeholder button is rendered.
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          consoleUrl: "https://console.example.test",
          phase: "Provisioning",
          status: "",
        }}
        gatewayId="gateway-1"
      />
    ));

    expect(
      screen.queryByRole("link", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeNull();
    expect(
      screen.queryByRole("button", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeNull();
  });

  it("shows a disabled console button while the console is still provisioning", () => {
    // Once the gateway is ready to connect the button appears, but until the
    // control plane publishes the console address it stays disabled (with a
    // "Provisioning the console" tooltip) rather than hidden, so its eventual
    // availability is discoverable.
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          consoleUrl: undefined,
          phase: "Running",
          status: "Ready",
        }}
        gatewayId="gateway-1"
      />
    ));

    const consoleButton = screen.getByRole("button", {
      name: "Open console for Team gateway in a new tab",
    });
    expect(consoleButton.getAttribute("aria-disabled")).toBe("true");
    // It is a disabled button, not an actionable link, so it has no destination.
    expect(
      screen.queryByRole("link", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeNull();
  });

  it("hides the provisioning timeline for a healthy gateway visited from another page", () => {
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          provisioningConditions: completedProvisioningConditions,
          status: "Healthy",
        }}
        gatewayId="gateway-1"
      />
    ));

    expect(
      screen.queryByRole("list", { name: "Provisioning progress" }),
    ).toBeNull();
    expect(
      screen.getByRole("tablist").closest("section")?.className,
    ).not.toContain("pf-m-secondary");
  });

  // Verifies: GTW-PROG-06.02
  it("hides the provisioning timeline while only the bootstrap marker is pending", () => {
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          provisioningConditions: [
            ...completedProvisioningConditions,
            {
              conditionStatus: "Pending" as const,
              message: "",
              type: "DefaultWorkspaceBootstrapReady",
            },
          ],
          status: "Healthy",
        }}
        gatewayId="gateway-1"
      />
    ));

    expect(
      screen.queryByRole("list", { name: "Provisioning progress" }),
    ).toBeNull();
  });

  it("keeps the provisioning timeline for the provisioning session", () => {
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          provisioningConditions: completedProvisioningConditions,
          status: "Healthy",
        }}
        gatewayId="gateway-1"
        isProvisioningSession
      />
    ));

    expect(
      screen.getByRole("list", { name: "Provisioning progress" }),
    ).toBeTruthy();
  });

  it("shows connection commands for failed and degraded gateways", () => {
    for (const phase of ["Failed", "Degraded"]) {
      const { unmount } = renderPage(() => (
        <GatewayPage
          gateway={{
            ...gatewayResponse("gateway-1", "Team gateway"),
            phase,
            status: phase === "Failed" ? "apply error" : "CrashLoopBackOff",
          }}
          gatewayId="gateway-1"
        />
      ));

      expect(screen.queryByText("Waiting for gateway provisioning")).toBeNull();
      unmount();
    }
  });

  it("shows degraded gateway health with the affected sandbox count", () => {
    mockServiceAccountCollection();
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          activeSandboxCount: 3,
          consoleUrl: "https://console.example.test",
          phase: "Running",
          status: "Degraded",
        }}
        gatewayId="gateway-1"
      />
    ));

    expect(screen.getByText("Gateway needs attention")).toBeTruthy();
    expect(
      screen.getByText(
        "Connection health is degraded. 3 active sandboxes may be affected.",
      ),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "View all sandboxes" })
        .getAttribute("href"),
    ).toBe("https://console.example.test/sandboxes");
  });

  it("shows service-account expiration on Overview and Service accounts", async () => {
    const user = userEvent.setup();
    gatewayOperations.listOpenShellGatewayServiceAccounts.mockResolvedValue({
      capabilities: {
        allowedRoles: ["openshell-user"],
        canCreate: true,
        canManageAll: true,
      },
      items: [
        {
          clientId: "service-client",
          createdAt: "2026-08-21T12:00:00Z",
          createdByUserId: "user-1",
          expiresAt: new Date(
            Date.now() + 3 * 24 * 60 * 60 * 1000,
          ).toISOString(),
          gatewayId: "gateway-1",
          id: "account-1",
          name: "release-bot",
          role: "openshell-user",
          status: "ready",
          subject: "service-subject",
          updatedAt: "2026-08-21T12:00:00Z",
          workspaces: [],
        },
      ],
      page: 1,
      size: 20,
      total: 1,
      workspaceVisibility: { status: "available" },
    });
    renderPage(() => (
      <GatewayPage
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));

    expect(
      await screen.findByText(
        "1 gateway service account expires within 7 days",
      ),
    ).toBeTruthy();

    await user.click(
      screen.getByRole("tab", { name: "Gateway service accounts" }),
    );

    expect(
      screen.getAllByText("1 gateway service account expires within 7 days")
        .length,
    ).toBe(1);
  });

  it("encodes service-account and detail tabs through its host", async () => {
    const user = userEvent.setup();
    const onTabChange = vi.fn();
    renderPage(() => (
      <GatewayPage
        activeTab="connection"
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
        onTabChange={onTabChange}
      />
    ));

    expect(
      screen.queryByRole("button", {
        name: "Create or manage service accounts",
      }),
    ).toBeNull();

    await user.click(
      screen.getByRole("tab", { name: "Gateway service accounts" }),
    );
    expect(onTabChange).toHaveBeenCalledWith("service-accounts");

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(onTabChange).toHaveBeenCalledWith("details");
  });

  it("blocks a tab switch that would discard an unacknowledged secret", async () => {
    mockServiceAccountCollection();
    gatewayOperations.createOpenShellGatewayServiceAccount.mockResolvedValue(
      serviceAccountCreateResult,
    );
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));

    await user.click(
      screen.getByRole("tab", { name: "Gateway service accounts" }),
    );
    await user.click(await findToolbarServiceAccountCreate());
    await user.type(
      screen.getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const secret =
      await screen.findByLabelText<HTMLInputElement>("Client secret");
    expect(secret.value).toBe("one-time-client-secret");

    // Switching tabs would unmount the dialog and discard the secret, so the
    // loss confirmation must intercept it instead of losing it silently.
    await user.click(
      screen.getByRole("tab", { hidden: true, name: "Connection" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: /Leave without saving the client secret\?$/u,
    });
    expect(dialog).toBeTruthy();
    expect(
      dialog.querySelector(".pf-v6-c-modal-box__title-icon"),
    ).not.toBeNull();
    expect(
      within(dialog).getByRole("button", { name: "Leave setup" }).className,
    ).toContain("pf-m-danger");

    // Returning keeps the secret available and stays on the tab.
    await user.click(screen.getByRole("button", { name: "Return to setup" }));
    expect(
      screen.getByRole("dialog", { name: "Set up release-bot" }),
    ).toBeTruthy();
    expect(screen.getByLabelText<HTMLInputElement>("Client secret").value).toBe(
      "one-time-client-secret",
    );
  });

  it("discards the one-time secret only after confirming the tab switch", async () => {
    mockServiceAccountCollection();
    gatewayOperations.createOpenShellGatewayServiceAccount.mockResolvedValue(
      serviceAccountCreateResult,
    );
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));

    await user.click(
      screen.getByRole("tab", { name: "Gateway service accounts" }),
    );
    await user.click(await findToolbarServiceAccountCreate());
    await user.type(
      screen.getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    await screen.findByLabelText<HTMLInputElement>("Client secret");

    await user.click(
      screen.getByRole("tab", { hidden: true, name: "Connection" }),
    );
    await user.click(screen.getByRole("button", { name: "Leave setup" }));

    expect(screen.queryByLabelText("Client secret")).toBeNull();
    expect(
      screen.queryByRole("dialog", { name: "Set up release-bot" }),
    ).toBeNull();
    expect(
      screen.queryByRole("button", {
        name: "Create or manage service accounts",
      }),
    ).toBeNull();
  });

  it("blocks a tab switch while a create request is still pending", async () => {
    mockServiceAccountCollection();
    let resolveCreate: (
      value: typeof serviceAccountCreateResult,
    ) => void = () => undefined;
    gatewayOperations.createOpenShellGatewayServiceAccount.mockReturnValue(
      new Promise<typeof serviceAccountCreateResult>((resolve) => {
        resolveCreate = resolve;
      }),
    );
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));

    await user.click(
      screen.getByRole("tab", { name: "Gateway service accounts" }),
    );
    await user.click(await findToolbarServiceAccountCreate());
    await user.type(
      screen.getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );

    // The request has not resolved, so navigating away could discard the
    // eventual one-time secret; the guard intercepts the switch.
    await user.click(
      screen.getByRole("tab", { hidden: true, name: "Connection" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: /Leave without saving the client secret\?$/u,
    });
    expect(dialog).toBeTruthy();
    expect(
      dialog.querySelector(".pf-v6-c-modal-box__title-icon"),
    ).not.toBeNull();

    resolveCreate(serviceAccountCreateResult);
  });

  it("polls gateway details until its lifecycle reaches a terminal state", async () => {
    vi.useFakeTimers();
    gatewayOperations.getGateway
      .mockResolvedValueOnce({
        ...gatewayResponse("gateway-1", "Team gateway"),
        phase: "Provisioning",
        status: "",
      })
      .mockResolvedValue({
        ...gatewayResponse("gateway-1", "Team gateway"),
        consoleUrl: "https://console.example.com",
        phase: "Running",
        status: "",
      });

    const view = renderPage(() => <GatewayPage gatewayId="gateway-1" />);
    await act(async () => vi.advanceTimersByTimeAsync(0));

    expect(screen.getAllByText("Provisioning").length).toBeGreaterThan(0);
    expect(gatewayOperations.getGateway).toHaveBeenCalledOnce();

    await act(async () => vi.advanceTimersByTimeAsync(5_000));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await vi.advanceTimersByTimeAsync(1);
    });

    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
    expect(screen.getAllByText("Running").length).toBeGreaterThan(0);

    await act(async () => vi.advanceTimersByTimeAsync(10_000));

    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
    view.unmount();
  });

  it("shows the installation command when the reconciled version arrives", async () => {
    vi.useFakeTimers();
    const clipboardWrite = vi.spyOn(navigator.clipboard, "writeText");
    gatewayOperations.getGateway
      .mockResolvedValueOnce({
        ...gatewayResponse("gateway-1", "Team gateway"),
        consoleUrl: "https://console.example.com",
        gatewayVersion: undefined,
      })
      .mockResolvedValue({
        ...gatewayResponse("gateway-1", "Team gateway"),
        consoleUrl: "https://console.example.com",
        gatewayVersion: "v0.0.109-rh9a8f8",
      });

    const view = renderPage(() => <GatewayPage gatewayId="gateway-1" />);
    await act(async () => vi.advanceTimersByTimeAsync(0));
    openConnectionTab();
    fireEvent.click(screen.getByRole("button", { name: "Copy all commands" }));

    expect(gatewayOperations.getGateway).toHaveBeenCalledOnce();
    expect(clipboardWrite).toHaveBeenLastCalledWith(
      expect.not.stringContaining("OPENSHELL_VERSION="),
    );

    await act(async () => vi.advanceTimersByTimeAsync(5_000));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await vi.advanceTimersByTimeAsync(1);
    });

    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole("button", { name: "Copy all commands" }));
    expect(clipboardWrite).toHaveBeenLastCalledWith(
      expect.stringContaining("OPENSHELL_VERSION=v0.0.109"),
    );

    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
    view.unmount();
  });

  // Verifies: OSG-CON-09.01
  it("enables the console button once the console address arrives without a refresh", async () => {
    vi.useFakeTimers();
    // Pin the clock to keep this test independent of the host clock.
    vi.setSystemTime(new Date("2026-08-10T14:31:00Z"));
    // A routed gateway reaches Running before its console pod can serve, so the
    // first fetch has no console URL and the button renders disabled. The control
    // plane publishes it a moment later; the page must keep polling and enable
    // the button on its own.
    gatewayOperations.getGateway
      .mockResolvedValueOnce({
        ...gatewayResponse("gateway-1", "Team gateway"),
        consoleUrl: undefined,
        phase: "Running",
        status: "Ready",
      })
      .mockResolvedValue({
        ...gatewayResponse("gateway-1", "Team gateway"),
        consoleUrl: "https://console.example.com",
        phase: "Running",
        status: "Ready",
      });

    const view = renderPage(() => <GatewayPage gatewayId="gateway-1" />);
    await act(async () => vi.advanceTimersByTimeAsync(0));

    expect(gatewayOperations.getGateway).toHaveBeenCalledOnce();
    // Disabled placeholder button, not yet an actionable link.
    expect(
      screen
        .getByRole("button", {
          name: "Open console for Team gateway in a new tab",
        })
        .getAttribute("aria-disabled"),
    ).toBe("true");
    expect(
      screen.queryByRole("link", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeNull();

    await act(async () => vi.advanceTimersByTimeAsync(5_000));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await vi.advanceTimersByTimeAsync(1);
    });

    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
    // The console URL is published, so the button becomes an actionable link.
    expect(
      screen.getByRole("link", {
        name: "Open console for Team gateway in a new tab",
      }),
    ).toBeTruthy();

    // The console URL is published, so polling stops.
    await act(async () => vi.advanceTimersByTimeAsync(10_000));
    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
    view.unmount();
  });

  it("resolves the managed-cluster name on gateway details", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          clusterId: "cluster-east",
        }}
        gatewayId="gateway-1"
      />
    ));

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(await screen.findByText("Cluster East")).toBeTruthy();
    expect(screen.queryByText("cluster-east")).toBeNull();
    expect(getGatewayPlacementMock).toHaveBeenCalledWith(
      "cluster-east",
      expect.any(AbortSignal),
    );
  });

  it("retries managed-cluster name resolution on gateway details", async () => {
    const user = userEvent.setup();
    getGatewayPlacementMock
      .mockRejectedValueOnce(new Error("unavailable"))
      .mockResolvedValue({
        id: "cluster-east",
        name: "Cluster East",
        status: "Ready",
      });
    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          clusterId: "cluster-east",
        }}
        gatewayId="gateway-1"
      />
    ));

    await user.click(screen.getByRole("tab", { name: "Details" }));
    await user.click(await screen.findByRole("button", { name: "Retry" }));

    expect(await screen.findByText("Cluster East")).toBeTruthy();
    expect(getGatewayPlacementMock).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-GLIS-31.01
  it("shows an empty state when there are no gateways", () => {
    renderPage(() => <GatewaysPage gateways={[]} />);

    expect(
      screen.getByRole("heading", {
        level: 2,
        name: "No gateways",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText("Provisioned gateways will appear here."),
    ).toBeTruthy();
    const provisionLinks = screen.getAllByRole("link", {
      name: "Provision gateway",
    });
    // The toolbar action and the empty-state action.
    expect(provisionLinks).toHaveLength(2);
    expect(provisionLinks.map((link) => link.getAttribute("href"))).toEqual([
      "/gateways/new",
      "/gateways/new",
    ]);
  });

  // Verifies: WEB-GLIS-31.02
  it("offers only clear filters when no gateway matches the search", () => {
    renderPage(() => (
      <GatewaysPage
        collectionState={{
          page: 1,
          search: "zzz",
          size: 20,
          sortDirection: "asc",
          sortField: "name",
        }}
        gateways={[]}
      />
    ));

    expect(
      screen.getByRole("heading", { level: 2, name: "No matching gateways" }),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Clear filters" })).toBeTruthy();
    expect(
      screen.getAllByRole("link", { name: "Provision gateway" }),
    ).toHaveLength(1);
  });

  // Verifies: WEB-GLIS-32.01, WEB-GLIS-32.02, WEB-GLIS-32.03
  it("shows and dismisses a deletion receipt after detail navigation", async () => {
    const user = userEvent.setup();
    const onDismissDeletedGateway = vi.fn();
    renderPage(() => (
      <GatewaysPage
        deletedGatewayName="Team gateway"
        gateways={[]}
        onDismissDeletedGateway={onDismissDeletedGateway}
      />
    ));

    expect(
      await screen.findByText("Gateway Team gateway deleted"),
    ).toBeTruthy();
    expect(
      screen.getByText(/being torn down in the background\.$/u),
    ).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByText("Gateway Team gateway deleted")).toBeNull();
    // The host clears the delete result from the navigation state.
    expect(onDismissDeletedGateway).toHaveBeenCalledOnce();
  });

  it("loads the gateway list from the API", async () => {
    listGatewaysMock.mockResolvedValue({
      items: [
        gatewayResponse("openshell-gateway-test", "openshell-gateway-test"),
      ],
      page: 1,
      size: 20,
      total: 1,
    });

    renderPage(GatewaysPage);

    expect(screen.getByLabelText("Loading gateways")).toBeTruthy();
    expect(
      await screen.findByRole("link", { name: "openshell-gateway-test" }),
    ).toBeTruthy();
  });

  it("polls the current gateway page once until its lifecycles are terminal", async () => {
    vi.useFakeTimers();
    listGatewaysMock
      .mockResolvedValueOnce({
        items: [
          {
            ...gatewayResponse("gateway-1", "Team gateway"),
            phase: "Provisioning",
            status: "",
          },
        ],
        page: 1,
        size: 20,
        total: 1,
      })
      .mockResolvedValue({
        items: [
          {
            ...gatewayResponse("gateway-1", "Team gateway"),
            consoleUrl: "https://console.example.com",
            phase: "Running",
            status: "",
          },
        ],
        page: 1,
        size: 20,
        total: 1,
      });

    const view = renderPage(GatewaysPage);
    await act(async () => vi.advanceTimersByTimeAsync(0));

    expect(screen.getByText("Provisioning")).toBeTruthy();
    expect(listGatewaysMock).toHaveBeenCalledOnce();

    await act(async () => vi.advanceTimersByTimeAsync(5_000));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await vi.advanceTimersByTimeAsync(1);
    });

    expect(listGatewaysMock).toHaveBeenCalledTimes(2);
    expect(screen.getByText("Running")).toBeTruthy();

    await act(async () => vi.advanceTimersByTimeAsync(10_000));

    expect(listGatewaysMock).toHaveBeenCalledTimes(2);
    view.unmount();
  });

  it("normalizes search before invoking the gateway entry port", async () => {
    listGatewaysMock.mockResolvedValue({
      items: [gatewayResponse("gateway-1", "Team gateway")],
      page: 1,
      size: 20,
      total: 1,
    });

    renderPage(() => (
      <GatewaysPage
        collectionState={{
          page: 1,
          search: "  Team gateway  ",
          size: 20,
          sortDirection: "asc",
          sortField: "name",
        }}
      />
    ));

    await screen.findByRole("link", { name: "Team gateway" });
    expect(listGatewaysMock).toHaveBeenCalledWith(
      {
        page: 1,
        search: "Team gateway",
        size: 20,
        sortDirection: "asc",
        sortField: "name",
      },
      expect.any(AbortSignal),
    );
  });

  it("requests one new page from the bottom pagination control", async () => {
    const user = userEvent.setup();
    listGatewaysMock.mockImplementation(
      (request: { page: number; size: number }) =>
        Promise.resolve({
          items: [
            gatewayResponse(
              `gateway-${String(request.page)}`,
              `Gateway page ${String(request.page)}`,
            ),
          ],
          page: request.page,
          size: request.size,
          total: 21,
        }),
    );
    renderPage(GatewaysPage);

    await screen.findByRole("link", { name: "Gateway page 1" });
    const bottomPagination = screen
      .getAllByRole("button", { name: "Go to next page" })
      .find((button) => button.closest(".pf-v6-c-pagination.pf-m-bottom"));
    expect(bottomPagination).toBeTruthy();
    await user.click(bottomPagination as HTMLButtonElement);
    await screen.findByRole("link", { name: "Gateway page 2" });

    expect(listGatewaysMock).toHaveBeenCalledTimes(2);
    expect(listGatewaysMock.mock.calls[1]?.[0]).toMatchObject({ page: 2 });
  });

  it("requests a selected page size from the first page", async () => {
    const user = userEvent.setup();
    listGatewaysMock.mockImplementation(
      (request: { page: number; size: number }) =>
        Promise.resolve({
          items: [
            gatewayResponse(
              `gateway-${String(request.size)}`,
              `Gateway page size ${String(request.size)}`,
            ),
          ],
          page: request.page,
          size: request.size,
          total: 51,
        }),
    );
    const { container } = renderPage(GatewaysPage);

    await screen.findByRole("link", { name: "Gateway page size 20" });
    const pageSizeToggle = container.querySelector(
      "#gateways-pagination-top-toggle",
    );
    expect(pageSizeToggle).toBeInstanceOf(HTMLButtonElement);
    await user.click(pageSizeToggle as HTMLButtonElement);
    await user.click(screen.getByRole("menuitem", { name: "50 per page" }));

    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenLastCalledWith(
        expect.objectContaining({ page: 1, size: 50 }),
        expect.any(AbortSignal),
      );
    });
    expect(
      await screen.findByRole("link", { name: "Gateway page size 50" }),
    ).toBeTruthy();
    await user.click(pageSizeToggle as HTMLButtonElement);
    expect(
      screen
        .getByRole("menuitem", { name: "50 per page" })
        .classList.contains("pf-m-selected"),
    ).toBe(true);
  });

  it("refreshes the gateway list", async () => {
    const user = userEvent.setup();
    listGatewaysMock.mockResolvedValue({
      items: [
        gatewayResponse("openshell-gateway-test", "openshell-gateway-test"),
      ],
      page: 1,
      size: 20,
      total: 1,
    });
    renderPage(GatewaysPage);

    await screen.findByRole("link", { name: "openshell-gateway-test" });
    const filter = screen.getByRole("textbox", {
      name: "Filter by name, status, or endpoint",
    });
    fireEvent.change(filter, { target: { value: "openshell" } });
    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenCalledTimes(2);
    });
    await user.click(screen.getByRole("button", { name: "Refresh gateways" }));

    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenCalledTimes(3);
    });
    expect(filter.getAttribute("value")).toBe("openshell");
  });

  it("debounces rapid gateway filters into one API request", async () => {
    const user = userEvent.setup();
    listGatewaysMock.mockResolvedValue({
      items: [gatewayResponse("gateway-1", "Team gateway")],
      page: 1,
      size: 20,
      total: 1,
    });
    renderPage(GatewaysPage);
    await screen.findByRole("link", { name: "Team gateway" });
    listGatewaysMock.mockClear();

    await user.type(
      screen.getByRole("textbox", {
        name: "Filter by name, status, or endpoint",
      }),
      "east",
    );

    expect(listGatewaysMock).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenCalledWith(
        expect.objectContaining({ search: "east" }),
        expect.any(AbortSignal),
      );
    });
    expect(listGatewaysMock).toHaveBeenCalledOnce();
  });

  // Verifies: WEB-GLIS-30.01
  it("keeps the page header when the gateway list fails to load", async () => {
    listGatewaysMock.mockRejectedValue(
      new GatewayOperationError("unavailable"),
    );

    renderPage(GatewaysPage);

    const alert = await screen.findByRole("alert");
    expect(alert.classList.contains("pf-m-danger")).toBe(true);
    expect(alert.classList.contains("pf-m-inline")).toBe(true);
    expect(within(alert).getByText("Couldn't load gateways")).toBeTruthy();
    expect(
      within(alert).getByText("The gateways couldn't be loaded. Try again."),
    ).toBeTruthy();
    const retry = within(alert).getByRole<HTMLButtonElement>("button", {
      name: "Retry",
    });
    expect(retry.disabled).toBe(false);
    expect(
      screen.getByRole("heading", { level: 1, name: "OpenShell gateways" }),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "Provision gateway" })
        .getAttribute("href"),
    ).toBe("/gateways/new");
    expect(screen.queryByText("No gateways")).toBeNull();
    expect(document.activeElement).toBe(document.body);
  });

  // Verifies: WEB-GLIS-30.02
  it("disables Retry and shows progress until the gateway list loads", async () => {
    const user = userEvent.setup();
    let resolveRetry: (value: unknown) => void = () => undefined;
    listGatewaysMock
      .mockRejectedValueOnce(new GatewayOperationError("unavailable"))
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveRetry = resolve;
        }),
      );

    renderPage(GatewaysPage);

    const alert = await screen.findByRole("alert");
    const retry = within(alert).getByRole<HTMLButtonElement>("button", {
      name: "Retry",
    });
    await user.click(retry);

    await waitFor(() => {
      expect(retry.disabled).toBe(true);
    });
    expect(within(retry).getByRole("progressbar")).toBeTruthy();
    expect(listGatewaysMock).toHaveBeenCalledTimes(2);

    resolveRetry({
      items: [gatewayResponse("gateway-1", "Team gateway")],
      page: 1,
      size: 20,
      total: 1,
    });

    expect(
      await screen.findByRole("link", { name: "Team gateway" }),
    ).toBeTruthy();
    expect(screen.queryByText("Couldn't load gateways")).toBeNull();
  });

  // Verifies: WEB-GLIS-30.03
  it("keeps the recoverable error when a gateway list retry fails", async () => {
    const user = userEvent.setup();
    let rejectRetry: (reason: Error) => void = () => undefined;
    listGatewaysMock
      .mockRejectedValueOnce(new GatewayOperationError("unavailable"))
      .mockReturnValueOnce(
        new Promise((_resolve, reject) => {
          rejectRetry = reject;
        }),
      );

    renderPage(GatewaysPage);

    const alert = await screen.findByRole("alert");
    const retry = within(alert).getByRole<HTMLButtonElement>("button", {
      name: "Retry",
    });
    await user.click(retry);
    await waitFor(() => {
      expect(retry.disabled).toBe(true);
    });

    rejectRetry(new GatewayOperationError("unavailable"));

    await waitFor(() => {
      expect(retry.disabled).toBe(false);
    });
    expect(listGatewaysMock).toHaveBeenCalledTimes(2);
    expect(screen.getByText("Couldn't load gateways")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retry" })).toBe(retry);
  });

  // Verifies: WEB-GLIS-30.04
  it("offers no retry when the gateway list is denied", async () => {
    listGatewaysMock.mockRejectedValue(new GatewayOperationError("denied"));

    renderPage(GatewaysPage);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("You can't view gateways")).toBeTruthy();
    expect(
      within(alert).getByText(
        "You do not have permission to do this. Ask a platform admin for help.",
      ),
    ).toBeTruthy();
    expect(within(alert).queryByRole("button", { name: "Retry" })).toBeNull();
    expect(
      screen.getByRole("heading", { level: 1, name: "OpenShell gateways" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-GLIS-30.01
  it("treats a not-found gateway list failure as recoverable", async () => {
    listGatewaysMock.mockRejectedValue(new GatewayOperationError("not-found"));

    renderPage(GatewaysPage);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Couldn't load gateways")).toBeTruthy();
    expect(within(alert).getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  // Verifies: WEB-GLIS-30.07
  it("shows a labelled spinner in place of the table while the list loads", () => {
    listGatewaysMock.mockReturnValue(new Promise(() => undefined));

    renderPage(GatewaysPage);

    expect(screen.getByLabelText("Loading gateways")).toBeTruthy();
    expect(
      screen.getByRole("heading", { level: 1, name: "OpenShell gateways" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Provision gateway" }),
    ).toBeTruthy();
    expect(screen.queryByText("No gateways")).toBeNull();
  });

  // Verifies: WEB-GLIS-30.05
  it("offers retry and a way back when a gateway fails to load", async () => {
    const user = userEvent.setup();
    gatewayOperations.getGateway
      .mockRejectedValueOnce(new GatewayOperationError("unknown"))
      .mockResolvedValueOnce(gatewayResponse("gw-1", "Team gateway"));

    renderPage(() => <GatewayPage gatewayId="gw-1" />);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Couldn't load the gateway")).toBeTruthy();
    expect(
      within(alert).getByText("The gateway couldn't be loaded. Try again."),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Go to gateways" }).getAttribute("href"),
    ).toBe("/");
    expect(screen.queryByRole("heading", { level: 1 })).toBeNull();
    expect(screen.queryByRole("tab")).toBeNull();
    expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();

    await user.click(within(alert).getByRole("button", { name: "Retry" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: "Team gateway" }),
    ).toBeTruthy();
    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-GLIS-30.05
  it("keeps the gateway alert with Retry disabled while a retry is in flight", async () => {
    const user = userEvent.setup();
    let rejectRetry: (reason: Error) => void = () => undefined;
    gatewayOperations.getGateway
      .mockRejectedValueOnce(new GatewayOperationError("unknown"))
      .mockReturnValueOnce(
        new Promise((_resolve, reject) => {
          rejectRetry = reject;
        }),
      );

    renderPage(() => <GatewayPage gatewayId="gw-1" />);

    const alert = await screen.findByRole("alert");
    const retry = within(alert).getByRole<HTMLButtonElement>("button", {
      name: "Retry",
    });
    await user.click(retry);

    await waitFor(() => {
      expect(retry.disabled).toBe(true);
    });
    expect(within(retry).getByRole("progressbar")).toBeTruthy();
    expect(screen.queryByLabelText("Loading the gateway")).toBeNull();
    expect(screen.getByRole("link", { name: "Go to gateways" })).toBeTruthy();

    rejectRetry(new GatewayOperationError("unknown"));

    await waitFor(() => {
      expect(retry.disabled).toBe(false);
    });
    expect(screen.getByText("Couldn't load the gateway")).toBeTruthy();
    expect(gatewayOperations.getGateway).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-GLIS-30.06
  it("distinguishes a denied gateway from a missing one", async () => {
    gatewayOperations.getGateway.mockRejectedValue(
      new GatewayOperationError("denied"),
    );
    const { unmount } = renderPage(() => <GatewayPage gatewayId="gw-1" />);

    let alert = await screen.findByRole("alert");
    expect(within(alert).getByText("You can't view this gateway")).toBeTruthy();
    expect(
      within(alert).getByText(
        "You do not have permission to do this. Ask a platform admin for help.",
      ),
    ).toBeTruthy();
    expect(within(alert).queryByRole("button", { name: "Retry" })).toBeNull();
    expect(
      screen.getByRole("link", { name: "Go to gateways" }).getAttribute("href"),
    ).toBe("/");
    unmount();

    gatewayOperations.getGateway.mockRejectedValue(
      new GatewayOperationError("not-found"),
    );
    renderPage(() => <GatewayPage gatewayId="gw-2" />);

    alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Gateway not found")).toBeTruthy();
    expect(
      within(alert).getByText(
        "The gateway may have been deleted, or you may no longer have access to it.",
      ),
    ).toBeTruthy();
    expect(within(alert).queryByRole("button", { name: "Retry" })).toBeNull();
    expect(
      screen.getByRole("link", { name: "Go to gateways" }).getAttribute("href"),
    ).toBe("/");
  });

  // Verifies: WEB-GLIS-30.07
  it("shows a labelled spinner while a gateway loads", () => {
    gatewayOperations.getGateway.mockReturnValue(new Promise(() => undefined));

    renderPage(() => <GatewayPage gatewayId="gw-1" />);

    expect(screen.getByLabelText("Loading the gateway")).toBeTruthy();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("delegates authoritative sort and filter state to its host", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    renderPage(() => (
      <GatewaysPage
        collectionState={{
          page: 1,
          search: "",
          size: 20,
          sortDirection: "asc",
          sortField: "name",
        }}
        gateways={[
          {
            clusterId: "cluster-west",
            clusterName: "West cluster",
            consoleUrl: "https://console.example.test/zulu",
            endpoint: "https://zulu.example.test:443",
            id: "zulu",
            name: "Zulu gateway",
            oidcAudience: "openshell-cli",
            oidcClientId: "openshell-cli",
            oidcIssuer: "https://issuer.example.test",
            status: "Ready",
          },
          {
            clusterId: "cluster-east",
            clusterName: "East cluster",
            consoleUrl: "https://console.example.test/alpha",
            endpoint: "https://alpha.example.test:443",
            id: "alpha",
            name: "Alpha gateway",
            oidcAudience: "openshell-cli",
            oidcClientId: "openshell-cli",
            oidcIssuer: "https://issuer.example.test",
            status: "Pending",
          },
        ]}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    const table = screen.getByRole("grid", { name: "OpenShell gateways" });
    await user.click(
      within(table).getByRole("button", { name: "Gateway name" }),
    );
    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        onlyMine: false,
        page: 1,
        search: "",
        size: 20,
        sortDirection: "desc",
        sortField: "name",
      },
      "sort",
    );

    await user.click(within(table).getByRole("button", { name: "Created" }));
    expect(onCollectionStateChange).toHaveBeenLastCalledWith(
      {
        onlyMine: false,
        page: 1,
        search: "",
        size: 20,
        sortDirection: "asc",
        sortField: "created",
      },
      "sort",
    );

    fireEvent.change(
      screen.getByRole("textbox", {
        name: "Filter by name, status, or endpoint",
      }),
      { target: { value: "East cluster" } },
    );
    expect(onCollectionStateChange).toHaveBeenLastCalledWith(
      {
        onlyMine: false,
        page: 1,
        search: "East cluster",
        size: 20,
        sortDirection: "asc",
        sortField: "name",
      },
      "filter",
    );
  });

  // Verifies: WEB-UIEX-07.01, WEB-UIEX-07.03
  it("renders the ownership filter as an on/off switch that requests the server-side filter", async () => {
    const user = userEvent.setup();
    listGatewaysMock.mockResolvedValue({
      items: [gatewayResponse("gateway-1", "Team gateway")],
      page: 1,
      size: 20,
      total: 1,
    });
    renderPage(GatewaysPage);
    await screen.findByRole("link", { name: "Team gateway" });

    // The control is a Switch (role "switch"), not a pressed-state button; its
    // visible label is its accessible name and its on/off state starts off and
    // is exposed to assistive technology (WEB-UIEX-07).
    const ownershipSwitch = screen.getByRole("switch", {
      checked: false,
      name: "Show only my gateways",
    });
    const ownershipToolbarRow = ownershipSwitch.closest(
      ".pf-v6-c-toolbar__content",
    );
    expect(
      screen
        .getAllByRole("button", { name: "1 - 1 of 1" })
        .find((button) => button.id === "gateways-pagination-top-toggle")
        ?.closest(".pf-v6-c-toolbar__content"),
    ).toBe(ownershipToolbarRow);
    expect(ownershipSwitch.getAttribute("aria-pressed")).toBeNull();
    listGatewaysMock.mockClear();

    // Turning the switch on requests the ownership filter from the server with
    // pagination reset to the first page (WEB-UIEX-07.03).
    await user.click(ownershipSwitch);
    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenCalledWith(
        expect.objectContaining({ onlyMine: true, page: 1 }),
        expect.any(AbortSignal),
      );
    });
    expect(
      screen.getByRole("switch", {
        checked: true,
        name: "Show only my gateways",
      }),
    ).toBeTruthy();

    // The switch is operable from the keyboard and turns the filter back off.
    listGatewaysMock.mockClear();
    screen
      .getByRole("switch", { checked: true, name: "Show only my gateways" })
      .focus();
    await user.keyboard(" ");
    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenCalledWith(
        expect.objectContaining({ onlyMine: false, page: 1 }),
        expect.any(AbortSignal),
      );
    });
    expect(
      screen.getByRole("switch", {
        checked: false,
        name: "Show only my gateways",
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-I18N-01, WEB-GLIS-02.10
  it("shows the created date and time in the shared format and Unknown when missing or invalid", () => {
    renderPage(() => (
      <GatewaysPage
        gateways={[
          previewGateway,
          {
            ...previewGateway,
            createdAt: undefined,
            id: "gw-a",
            name: "gw-a",
          },
          {
            ...previewGateway,
            createdAt: "not-a-date",
            id: "gw-b",
            name: "gw-b",
          },
        ]}
      />
    ));

    const validCell = createdCell("openshell-gateway-test");
    expect(validCell?.querySelector("time")?.getAttribute("datetime")).toBe(
      "2026-08-10T14:30:00Z",
    );
    expect(normalizeSpaces(validCell?.textContent)).toBe(
      "Aug 10, 2026, 2:30:00 PM UTC",
    );
    for (const name of ["gw-a", "gw-b"]) {
      const cell = createdCell(name);
      expect(cell?.textContent).toBe("Unknown");
      expect(cell?.querySelector("time")).toBeNull();
    }
    expect(screen.queryByText("not-a-date")).toBeNull();
  });

  // Verifies: WEB-GLIS-02.08
  it("shows Created in the browser's local time to the second with the time zone", () => {
    renderPage(
      () => (
        <GatewaysPage
          gateways={[
            {
              ...previewGateway,
              createdAt: "2026-12-17T04:35:25Z",
              id: "gw-a",
              name: "gw-a",
            },
          ]}
        />
      ),
      undefined,
      { locale: "en-US", timeZone: "America/New_York" },
    );

    const cell = createdCell("gw-a");
    expect(normalizeSpaces(cell?.textContent)).toBe(
      "Dec 16, 2026, 11:35:25 PM EST",
    );
    expect(cell?.querySelector("time")?.getAttribute("datetime")).toBe(
      "2026-12-17T04:35:25Z",
    );
  });

  // Verifies: WEB-GLIS-02.09
  it.skipIf(!hasLocaleData("de-DE"))("formats Created for the locale", () => {
    renderPage(
      () => (
        <GatewaysPage
          gateways={[
            {
              ...previewGateway,
              createdAt: "2026-12-17T04:35:25Z",
              id: "gw-a",
              name: "gw-a",
            },
          ]}
        />
      ),
      undefined,
      { locale: "de-DE", timeZone: "Europe/Berlin" },
    );

    expect(normalizeSpaces(createdCell("gw-a")?.textContent)).toBe(
      "17. Dez. 2026, 5:35:25 MEZ",
    );
  });

  it("links the gateway list to provisioning", () => {
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    expect(screen.getByRole("columnheader", { name: "Created" })).toBeTruthy();
    expect(
      normalizeSpaces(createdCell("openshell-gateway-test")?.textContent),
    ).toBe("Aug 10, 2026, 2:30:00 PM UTC");
    expect(
      screen
        .getByRole("link", { name: "Provision gateway" })
        .getAttribute("href"),
    ).toBe("/gateways/new");
  });

  // Verifies: OSG-SBX-05.01, OSG-SBX-05.02, WEB-GLIS-02.07
  it("shows Unknown for an unset sandbox count and Not available for an omitted service count", () => {
    renderPage(() => (
      <GatewaysPage
        gateways={[
          {
            ...previewGateway,
            activeSandboxCount: 3,
            exposedServiceCount: 0,
            id: "gw-busy",
            name: "gw-busy",
          },
          // activeSandboxCount deliberately omitted: an unset count must render
          // the Unknown value rather than a misleading zero.
          { ...previewGateway, id: "gw-idle", name: "gw-idle" },
        ]}
      />
    ));

    expect(
      screen.getByRole("columnheader", { name: "Sandboxes" }),
    ).toBeTruthy();

    const busyRow = screen.getByRole("row", { name: /gw-busy/u });
    expect(within(busyRow).getByText("3")).toBeTruthy();

    const idleRow = screen.getByRole("row", { name: /gw-idle/u });
    const sandboxCell = idleRow.querySelector("[data-label='Sandboxes']");
    expect(busyRow.querySelector("[data-label='Services']")?.textContent).toBe(
      "0",
    );
    expect(idleRow.querySelector("[data-label='Services']")?.textContent).toBe(
      "Not available",
    );
    expect(sandboxCell?.textContent).toBe("Unknown");
  });

  it("sorts the gateway list by creation date", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    const collectionState = {
      page: 1,
      search: "",
      size: 20,
      sortDirection: "asc" as const,
      sortField: "name" as const,
    };
    renderPage(() => (
      <GatewaysPage
        collectionState={collectionState}
        gateways={previewGateways}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    await user.click(screen.getByRole("button", { name: "Created" }));

    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        ...collectionState,
        onlyMine: false,
        page: 1,
        sortDirection: "asc",
        sortField: "created",
      },
      "sort",
    );
  });

  it("shows Created by only to platform admins and falls back when absent", () => {
    const adminPage = renderPage(
      () => (
        <GatewaysPage
          gateways={[
            { ...previewGateway, createdBy: "kim-developer" },
            { ...previewGateway, id: "gateway-2", name: "no-creator" },
          ]}
        />
      ),
      { isPlatformAdmin: true },
    );

    expect(
      screen.getByRole("columnheader", { name: "Created by" }),
    ).toBeTruthy();
    expect(screen.getByText("kim-developer")).toBeTruthy();
    const noCreatorRow = screen.getByRole("row", { name: /no-creator/u });
    expect(
      noCreatorRow.querySelector("[data-label='Created by']")?.textContent,
    ).toBe("Unknown");

    adminPage.unmount();
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    expect(
      screen.queryByRole("columnheader", { name: "Created by" }),
    ).toBeNull();
  });

  it("sorts the admin-only Created by column through the owner field", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    const collectionState = {
      page: 1,
      search: "",
      size: 20,
      sortDirection: "asc" as const,
      sortField: "name" as const,
    };
    renderPage(
      () => (
        <GatewaysPage
          collectionState={collectionState}
          gateways={previewGateways}
          onCollectionStateChange={onCollectionStateChange}
        />
      ),
      { isPlatformAdmin: true },
    );

    await user.click(screen.getByRole("button", { name: "Created by" }));

    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        ...collectionState,
        onlyMine: false,
        page: 1,
        sortDirection: "asc",
        sortField: "owner",
      },
      "sort",
    );
  });

  it("sorts the gateway list by active sandbox count", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    const collectionState = {
      page: 1,
      search: "",
      size: 20,
      sortDirection: "asc" as const,
      sortField: "name" as const,
    };
    renderPage(() => (
      <GatewaysPage
        collectionState={collectionState}
        gateways={previewGateways}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    await user.click(screen.getByRole("button", { name: "Sandboxes" }));

    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        ...collectionState,
        onlyMine: false,
        page: 1,
        sortDirection: "asc",
        sortField: "activeSandboxes",
      },
      "sort",
    );
  });

  // Verifies: WEB-GLIS-02.15
  it("sorts by Services from the keyboard", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    const collectionState = {
      page: 1,
      search: "",
      size: 20,
      sortDirection: "asc" as const,
      sortField: "name" as const,
    };
    renderPage(() => (
      <GatewaysPage
        collectionState={collectionState}
        gateways={servicesSortGateways}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    expect(columnSortState("Services")).toBe("none");
    screen.getByRole("button", { name: "Services" }).focus();
    await user.keyboard("{Enter}");

    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        ...collectionState,
        onlyMine: false,
        page: 1,
        sortDirection: "asc",
        sortField: "exposedServices",
      },
      "sort",
    );
  });

  // Verifies: WEB-GLIS-02.12, WEB-GLIS-02.15
  it("shows the Services sort state and reverses it", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    const collectionState = {
      page: 1,
      search: "",
      size: 20,
      sortDirection: "asc" as const,
      sortField: "exposedServices" as const,
    };
    renderPage(() => (
      <GatewaysPage
        collectionState={collectionState}
        gateways={servicesSortGateways}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    expect(columnSortState("Services")).toBe("ascending");
    expect(columnSortState("Created")).toBe("none");
    // The API returns the page in count order; the page keeps that order.
    expect(columnText("Gateway name")).toEqual([
      "gw-zero",
      "gw-two",
      "gw-ten",
      "gw-none",
    ]);
    expect(columnText("Services")).toEqual(["0", "2", "10", "Not available"]);

    await user.click(screen.getByRole("button", { name: "Services" }));

    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        ...collectionState,
        onlyMine: false,
        page: 1,
        sortDirection: "desc",
      },
      "sort",
    );
    expect(listGatewaysMock).not.toHaveBeenCalled();
  });

  // Verifies: WEB-GLIS-02.16
  it("keeps the Services column while it is the sort on a page with no counts", () => {
    renderPage(() => (
      <GatewaysPage
        collectionState={{
          page: 2,
          search: "",
          size: 20,
          sortDirection: "desc",
          sortField: "exposedServices",
        }}
        gateways={[{ ...previewGateway, canManageServices: false }]}
        onCollectionStateChange={vi.fn()}
      />
    ));

    expect(columnSortState("Services")).toBe("descending");
    expect(screen.getByText("Not available")).toBeTruthy();
  });

  // Verifies: WEB-GLIS-02.17
  it("shows the recoverable error when the API rejects the Services sort", async () => {
    listGatewaysMock.mockRejectedValue(new GatewayOperationError("unknown"));
    const onCollectionStateChange = vi.fn();

    renderPage(() => (
      <GatewaysPage
        collectionState={{
          page: 1,
          search: "",
          size: 20,
          sortDirection: "desc",
          sortField: "exposedServices",
        }}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Couldn't load gateways")).toBeTruthy();
    const retry = within(alert).getByRole<HTMLButtonElement>("button", {
      name: "Retry",
    });
    expect(retry.disabled).toBe(false);
    expect(
      screen.getByRole("heading", { level: 1, name: "OpenShell gateways" }),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "Provision gateway" })
        .getAttribute("href"),
    ).toBe("/gateways/new");
    expect(listGatewaysMock).toHaveBeenCalledOnce();
    expect(listGatewaysMock).toHaveBeenCalledWith(
      expect.objectContaining({
        sortDirection: "desc",
        sortField: "exposedServices",
      }),
      expect.any(AbortSignal),
    );
    expect(onCollectionStateChange).not.toHaveBeenCalled();
  });

  it("renders Running with a semantic icon and no label chip", () => {
    renderPage(() => (
      <GatewaysPage gateways={[{ ...previewGateway, status: "Running" }]} />
    ));

    const statusCell = screen.getByText("Running").closest("td");
    expect(statusCell?.querySelector(".pf-v6-c-label")).toBeNull();
    expect(
      statusCell?.querySelector(".pf-v6-c-icon__content.pf-m-success"),
    ).toBeTruthy();
  });

  // Verifies: WEB-GLIS-02.07
  it("omits the Services column without an enabled gateway", () => {
    renderPage(() => (
      <GatewaysPage
        gateways={[{ ...previewGateway, canManageServices: false }]}
      />
    ));
    expect(screen.queryByRole("columnheader", { name: "Services" })).toBeNull();
  });

  it("shows the Services column while an eligible gateway awaits inventory", () => {
    renderPage(() => (
      <GatewaysPage
        gateways={[{ ...previewGateway, canManageServices: true }]}
      />
    ));
    expect(screen.getByRole("columnheader", { name: "Services" })).toBeTruthy();
  });

  it("renders the mockup table columns, headers, and widths", () => {
    renderPage(() => <GatewaysPage gateways={previewGateways} />);
    const expectedColumns = [
      { name: "Gateway name", width: "25%" },
      { name: "Sandboxes", width: "15%" },

      { name: "Status", width: "15%" },
      { name: "Version", width: "10%" },
      { name: "Created", width: "20%" },
    ];
    const headers = screen.getAllByRole("columnheader");
    const dataHeaders = headers.filter((header) =>
      expectedColumns.some(({ name }) => header.textContent === name),
    );

    expect(dataHeaders.map((header) => header.textContent)).toEqual(
      expectedColumns.map(({ name }) => name),
    );
    expectedColumns.forEach(({ width }, index) => {
      expect(dataHeaders[index]?.className).toContain(
        `pf-m-width-${width.replace("%", "")}`,
      );
    });
    expect(screen.queryByRole("columnheader", { name: "Connect" })).toBeNull();
    expect(
      screen.queryByRole("columnheader", { name: "Created by" }),
    ).toBeNull();
    expect(
      screen.queryByRole("columnheader", { name: "Cluster type" }),
    ).toBeNull();
    expect(
      screen.queryByRole("columnheader", { name: "Gateway endpoint" }),
    ).toBeNull();
  });

  it("provides console, connection, and endpoint actions from the gateway row menu", async () => {
    const user = userEvent.setup();
    const writeText = vi.fn();
    Object.defineProperty(window.navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    expect(screen.queryByRole("link", { name: "View details" })).toBeNull();
    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );

    const consoleMenuItem = screen.getByRole("menuitem", {
      name: "Open gateway console",
    });
    expect(consoleMenuItem.getAttribute("href")).toBe(
      previewGateway.consoleUrl,
    );
    expect(consoleMenuItem.getAttribute("target")).toBe("_blank");
    expect(
      consoleMenuItem.querySelector(".pf-v6-c-menu__item-external-icon svg"),
    ).toBeTruthy();

    await user.click(
      screen.getByRole("menuitem", {
        name: "Connection command",
      }),
    );
    const connectionDialog = screen.getByRole("dialog");
    expect(
      within(connectionDialog).getByRole("heading", {
        name: "Connect to openshell-gateway-test",
      }),
    ).toBeTruthy();
    expect(
      within(connectionDialog).getByText(
        "Run this command in a terminal to add the gateway to the OpenShell CLI.",
      ),
    ).toBeTruthy();
    expect(within(connectionDialog).getByRole("code").textContent).toBe(
      [
        "openshell gateway add",
        "  --name openshell-gateway-test",
        "  --oidc-issuer https://issuer.example.test/realms/openshell",
        "  --oidc-client-id openshell-cli",
        "  --oidc-audience openshell-cli",
        "  https://gateway.example.test:443",
      ].join(" \\\n"),
    );
    const modalCloseButton = within(connectionDialog).getAllByRole("button", {
      name: "Close",
    })[1];
    expect(modalCloseButton).toBeTruthy();
    if (!modalCloseButton) {
      throw new Error("Expected the connection modal close button");
    }
    await user.click(modalCloseButton);

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Copy endpoint" }));
    expect(writeText).toHaveBeenCalledWith(previewGateway.endpoint);
    expect(
      await screen.findByText("Endpoint for openshell-gateway-test copied"),
    ).toBeTruthy();

    renameGatewayMock.mockResolvedValue(
      gatewayResponse("openshell-gateway-test", "Renamed gateway"),
    );
    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Rename gateway" }));
    const renameDialog = screen.getByRole("dialog", {
      name: "Rename openshell-gateway-test",
    });
    const nameInput = within(renameDialog).getByRole("textbox", {
      name: "Gateway name",
    });
    await user.clear(nameInput);
    await user.type(nameInput, "Renamed gateway");
    await user.click(
      within(renameDialog).getByRole("button", { name: "Rename gateway" }),
    );
    await waitFor(() => {
      expect(renameGatewayMock).toHaveBeenCalledWith(
        "openshell-gateway-test",
        "Renamed gateway",
      );
    });
    expect(
      await screen.findByText("Gateway renamed to Renamed gateway"),
    ).toBeTruthy();

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(
      screen.getByRole("menuitem", {
        name: "Delete gateway",
      }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete openshell-gateway-test?",
    });
    const title = dialog.querySelector(".pf-v6-c-modal-box__title");
    expect(title?.className).toContain("pf-m-warning");
    expect(
      title?.querySelector(".pf-v6-c-modal-box__title-icon svg"),
    ).toBeTruthy();
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));
    await waitFor(() => {
      expect(deleteGatewayMock).toHaveBeenCalledWith("openshell-gateway-test");
    });
    expect(
      await screen.findByText("Gateway openshell-gateway-test deleted"),
    ).toBeTruthy();
    // WEB-GLIS-32.01: the toast reports an accepted delete whose teardown
    // continues in the background.
    expect(
      screen.getByText(
        "The gateway is being removed from the platform. Its workload, database, and routing are being torn down in the background.",
      ),
    ).toBeTruthy();
  });

  it("keeps the confirmation open when gateway deletion fails", async () => {
    const user = userEvent.setup();
    deleteGatewayMock.mockRejectedValue(new Error("unavailable"));
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Delete gateway" }));
    const dialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete openshell-gateway-test?",
    });
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));

    expect(await within(dialog).findByText("Gateway not deleted")).toBeTruthy();
    expect(
      within(dialog).getByText("No changes were made. Try again."),
    ).toBeTruthy();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(
      screen.queryByRole("dialog", {
        name: "Warning alert:Permanently delete openshell-gateway-test?",
      }),
    ).toBeNull();
  });

  it("warns about active sandboxes without blocking deletion", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewaysPage gateways={[{ ...previewGateway, activeSandboxCount: 3 }]} />
    ));

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Delete gateway" }));
    const dialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete openshell-gateway-test?",
    });
    expect(
      within(dialog).getByText(
        "This gateway has 3 active sandboxes that will be disrupted by deletion.",
      ),
    ).toBeTruthy();

    // The warning is advisory: the delete button is still actionable.
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));
    await waitFor(() => {
      expect(deleteGatewayMock).toHaveBeenCalledWith("openshell-gateway-test");
    });
  });

  it("omits the sandbox warning when no sandboxes are active", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewaysPage gateways={[{ ...previewGateway, activeSandboxCount: 0 }]} />
    ));

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Delete gateway" }));
    const dialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete openshell-gateway-test?",
    });
    expect(within(dialog).queryByText(/active sandbox/u)).toBeNull();
  });

  // Verifies: WEB-UIEX-03
  it("explains the disabled rename while the name is unchanged", async () => {
    const user = userEvent.setup();
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Rename gateway" }));
    const dialog = screen.getByRole("dialog", {
      name: "Rename openshell-gateway-test",
    });
    const nameInput = within(dialog).getByRole("textbox", {
      name: "Gateway name",
    });
    const submit = within(dialog).getByRole("button", {
      name: "Rename gateway",
    });
    expect(submit.hasAttribute("disabled")).toBe(true);
    expect(within(dialog).getByText("Enter a new name.")).toBeTruthy();
    const describedBy = nameInput.getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(describedBy)?.textContent).toContain(
      "Enter a new name.",
    );

    await user.clear(nameInput);
    expect(submit.hasAttribute("disabled")).toBe(true);
    expect(within(dialog).getByText("This field is required.")).toBeTruthy();

    // A name of only spaces is still missing.
    await user.type(nameInput, " ");
    expect(submit.hasAttribute("disabled")).toBe(true);
    expect(within(dialog).getByText("This field is required.")).toBeTruthy();

    // Surrounding spaces do not change the name.
    await user.clear(nameInput);
    await user.type(nameInput, "openshell-gateway-test ");
    expect(submit.hasAttribute("disabled")).toBe(true);
    expect(within(dialog).getByText("Enter a new name.")).toBeTruthy();
    expect(within(dialog).queryByText("This field is required.")).toBeNull();

    await user.type(nameInput, "2");
    expect(within(dialog).queryByText("Enter a new name.")).toBeNull();
    expect(nameInput.getAttribute("aria-describedby")).toBeNull();
    expect(submit.hasAttribute("disabled")).toBe(false);
    expect(renameGatewayMock).not.toHaveBeenCalled();
  });

  it("validates and recovers from a failed gateway rename", async () => {
    const user = userEvent.setup();
    renameGatewayMock.mockRejectedValue(new Error("conflict"));
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Rename gateway" }));
    const dialog = screen.getByRole("dialog", {
      name: "Rename openshell-gateway-test",
    });
    const nameInput = within(dialog).getByRole("textbox", {
      name: "Gateway name",
    });
    await user.clear(nameInput);
    expect(
      within(dialog)
        .getByRole("button", { name: "Rename gateway" })
        .hasAttribute("disabled"),
    ).toBe(true);
    expect(within(dialog).getByText("This field is required.")).toBeTruthy();
    expect(renameGatewayMock).not.toHaveBeenCalled();

    await user.type(nameInput, "Existing gateway");
    await user.click(
      within(dialog).getByRole("button", { name: "Rename gateway" }),
    );
    expect(await within(dialog).findByText("Gateway not renamed")).toBeTruthy();
    expect(
      within(dialog).getByText(
        "No changes were made. Choose a different name or try again.",
      ),
    ).toBeTruthy();

    await user.clear(nameInput);
    await user.type(nameInput, "Another gateway");
    expect(within(dialog).queryByText("Gateway not renamed")).toBeNull();
  });

  it("reports and dismisses a failed endpoint copy", async () => {
    const user = userEvent.setup();
    Object.defineProperty(window.navigator, "clipboard", {
      configurable: true,
      value: { writeText: vi.fn().mockRejectedValue(new Error("denied")) },
    });
    renderPage(() => <GatewaysPage gateways={previewGateways} />);

    await user.click(
      screen.getByRole("button", {
        name: "Actions for openshell-gateway-test",
      }),
    );
    await user.click(
      screen.getByRole("menuitem", {
        name: "Copy endpoint",
      }),
    );

    expect(
      await screen.findByText(
        "Couldn't copy the endpoint for openshell-gateway-test",
      ),
    ).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(
      screen.queryByText(
        "Couldn't copy the endpoint for openshell-gateway-test",
      ),
    ).toBeNull();
  });

  // Verifies: WEB-VER-01.02
  it("shows the running version as its own column with Unknown (WEB-VER-01)", () => {
    renderPage(() => (
      <GatewaysPage
        gateways={[
          { ...previewGateway, gatewayVersion: "v0.1.2-rhaiv.7" },
          {
            ...previewGateway,
            gatewayVersion: undefined,
            id: "no-version",
            name: "no-version",
          },
        ]}
      />
    ));

    expect(screen.getByRole("columnheader", { name: "Version" })).toBeTruthy();
    const versionCell = screen.getByText("v0.1.2-rhaiv.7").closest("td");
    expect(versionCell?.getAttribute("data-label")).toBe("Version");
    // No chip on list rows (WEB-VER-01).
    expect(versionCell?.querySelector(".pf-v6-c-label")).toBeNull();
    const noVersionRow = screen.getByRole("row", { name: /no-version/u });
    expect(
      noVersionRow.querySelector("[data-label='Version']")?.textContent,
    ).toBe("Unknown");
  });

  it("sorts the gateway list by the version column (WEB-VER-01)", async () => {
    const user = userEvent.setup();
    const onCollectionStateChange = vi.fn();
    const collectionState = {
      page: 1,
      search: "",
      size: 20,
      sortDirection: "asc" as const,
      sortField: "name" as const,
    };
    renderPage(() => (
      <GatewaysPage
        collectionState={collectionState}
        gateways={previewGateways}
        onCollectionStateChange={onCollectionStateChange}
      />
    ));

    await user.click(screen.getByRole("button", { name: "Version" }));

    expect(onCollectionStateChange).toHaveBeenCalledWith(
      {
        ...collectionState,
        onlyMine: false,
        page: 1,
        sortDirection: "asc",
        sortField: "version",
      },
      "sort",
    );
  });

  // Verifies: WEB-VER-02.01, WEB-VER-05.01
  it("shows a running-version chip and Details field on the detail page (WEB-VER-02)", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gatewayId="gateway-1"
        gateway={{
          clusterId: "cluster-east",
          gatewayVersion: "v0.1.2-rhaiv.7",
          id: "gateway-1",
          name: "Team gateway",
          namespace: "openshell",
          phase: "Running",
          status: "Ready",
        }}
      />
    ));

    expect(
      screen.getByLabelText("Running version v0.1.2-rhaiv.7"),
    ).toBeTruthy();

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(screen.getByText("Version", { exact: true })).toBeTruthy();
    const detailsList = screen
      .getByText("Version", { exact: true })
      .closest("dl");
    expect(
      within(detailsList as HTMLElement).getByText("v0.1.2-rhaiv.7"),
    ).toBeTruthy();
  });

  // Verifies: WEB-VER-02.02
  it("omits the header chip and shows Unknown in Details without a version (WEB-VER-02)", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewayPage
        gatewayId="gateway-1"
        gateway={{
          clusterId: "cluster-east",
          id: "gateway-1",
          name: "Team gateway",
          namespace: "openshell",
          phase: "Running",
          status: "Ready",
        }}
      />
    ));

    expect(screen.queryByLabelText(/Running version/)).toBeNull();

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(descriptionValue("Version")).toBe("Unknown");
  });

  const bulkGateway = (
    id: string,
    name: string,
    canDelete: boolean,
  ): GatewayConnection => ({
    ...previewGateway,
    canDelete,
    clusterName: "local-kind",
    id,
    name,
  });

  // Verifies: WEB-UIEX-08.01, WEB-UIEX-08.02, WEB-UIEX-08.04
  it("selects eligible rows, reflects header states, and disables ineligible rows", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewaysPage
        gateways={[
          bulkGateway("gw-a", "gw-a", true),
          bulkGateway("gw-b", "gw-b", true),
          bulkGateway("gw-view", "gw-view", false),
        ]}
      />
    ));

    // The view-only row keeps a visible but disabled checkbox whose accessible
    // name explains why selection is unavailable; it is never selectable
    // (WEB-UIEX-08.04).
    const viewOnly = screen.getByRole("checkbox", {
      name: "Select gateway gw-view (deletion not permitted)",
    });
    expect((viewOnly as HTMLInputElement).disabled).toBe(true);

    // With nothing selected the toolbar shows no bulk action (WEB-UIEX-08.10).
    expect(screen.queryByRole("button", { name: /^Delete / })).toBeNull();

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    expect(screen.getByText("1 selected")).toBeTruthy();
    // One of two eligible rows selected: the header control is indeterminate.
    expect(
      screen.getByRole("checkbox", { name: "Select gateways on this page" }),
    ).toHaveProperty("indeterminate", true);
    expect(
      screen
        .getByRole("button", { name: "Delete 1 selected gateway" })
        .hasAttribute("disabled"),
    ).toBe(false);

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-b" }),
    );
    expect(screen.getByText("2 selected")).toBeTruthy();
    // Every eligible row on the page is selected: the header control is checked.
    expect(
      screen.getByRole("checkbox", {
        checked: true,
        name: "Select gateways on this page",
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-UIEX-08.10
  it("shows the selection control and no bulk action until a gateway is selected", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewaysPage
        gateways={[
          bulkGateway("gw-a", "gw-a", true),
          bulkGateway("gw-b", "gw-b", true),
        ]}
      />
    ));

    // The header bulk-selection control is visible before any selection, but
    // no bulk action is shown, enabled or disabled.
    expect(
      screen.getByRole("checkbox", { name: "Select gateways on this page" }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Delete / })).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Clear selection" }),
    ).toBeNull();

    const rowCheckbox = screen.getByRole("checkbox", {
      name: "Select gateway gw-a",
    });
    await user.click(rowCheckbox);
    expect(
      screen
        .getByRole("button", { name: "Delete 1 selected gateway" })
        .hasAttribute("disabled"),
    ).toBe(false);
    expect(
      screen.getByRole("button", { name: "Clear selection" }),
    ).toBeTruthy();

    // Deselecting the only selected gateway removes the bulk actions again.
    await user.click(rowCheckbox);
    expect(screen.queryByRole("button", { name: /^Delete / })).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Clear selection" }),
    ).toBeNull();
    expect(
      screen.getByRole("checkbox", { name: "Select gateways on this page" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-UIEX-08.10
  it("keeps bulk Delete visible and disabled while deletion requests run", async () => {
    const user = userEvent.setup();
    let finishDeletion: () => void = () => undefined;
    deleteGatewayMock.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          finishDeletion = resolve;
        }),
    );
    renderPage(() => (
      <GatewaysPage
        gateways={[
          bulkGateway("gw-a", "gw-a", true),
          bulkGateway("gw-b", "gw-b", true),
        ]}
      />
    ));

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Delete 1 selected gateway" }),
    );
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );
    await waitFor(() => {
      expect(deleteGatewayMock).toHaveBeenCalledWith("gw-a");
    });

    // While the request runs, bulk Delete stays visible but cannot start a
    // second deletion.
    const bulkDeleteButton = screen.getByRole("button", {
      hidden: true,
      name: /^Delete \d+ selected gateways?$/u,
    });
    expect(bulkDeleteButton.hasAttribute("disabled")).toBe(true);

    finishDeletion();
    await screen.findByText("1 gateway deletion accepted");
  });

  // Verifies: WEB-UIEX-08.01, WEB-UIEX-08.03
  it("selects and clears the current page from the header control", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewaysPage
        gateways={[
          bulkGateway("gw-a", "gw-a", true),
          bulkGateway("gw-b", "gw-b", true),
          bulkGateway("gw-view", "gw-view", false),
        ]}
      />
    ));

    const header = screen.getByRole("checkbox", {
      name: "Select gateways on this page",
    });
    await user.click(header);
    // Only the two eligible rows are selected; the view-only row is excluded.
    expect(screen.getByText("2 selected")).toBeTruthy();
    expect(
      screen.getByRole("checkbox", {
        checked: true,
        name: "Select gateway gw-a",
      }),
    ).toBeTruthy();

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateways on this page" }),
    );
    expect(screen.queryByText("2 selected")).toBeNull();
  });

  // Verifies: WEB-UIEX-08.03
  it("clears the selection when the search scope changes", async () => {
    listGatewaysMock.mockResolvedValue({
      items: [
        { ...gatewayResponse("gw-a", "gw-a"), canDelete: true },
        { ...gatewayResponse("gw-b", "gw-b"), canDelete: true },
      ],
      page: 1,
      size: 20,
      total: 2,
    });
    renderPage(GatewaysPage);
    await screen.findByRole("link", { name: "gw-a" });

    fireEvent.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    expect(screen.getByText("1 selected")).toBeTruthy();

    fireEvent.change(
      screen.getByRole("textbox", {
        name: "Filter by name, status, or endpoint",
      }),
      { target: { value: "gw-a" } },
    );
    // Changing the search scope clears the selection so a hidden row can never be
    // deleted unexpectedly (WEB-UIEX-08.03).
    expect(screen.queryByText("1 selected")).toBeNull();
  });

  // Verifies: WEB-UIEX-08.05
  it("confirms the bulk-delete scope and makes no deletion on cancel", async () => {
    const user = userEvent.setup();
    renderPage(() => (
      <GatewaysPage
        gateways={[
          { ...bulkGateway("gw-a", "gw-a", true), activeSandboxCount: 2 },
          bulkGateway("gw-b", "gw-b", true),
        ]}
      />
    ));

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-b" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Delete 2 selected gateways" }),
    );

    const dialog = screen.getByRole("dialog", {
      name: /Permanently delete 2 gateways\?/u,
    });
    expect(within(dialog).getByText("gw-a")).toBeTruthy();
    expect(within(dialog).getByText("gw-b")).toBeTruthy();
    // The bulk confirmation shares the per-row delete's active-sandbox warning.
    expect(
      within(dialog).getByText(
        "1 selected gateway has active sandboxes that will be disrupted by deletion.",
      ),
    ).toBeTruthy();

    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(deleteGatewayMock).not.toHaveBeenCalled();
    expect(
      screen.queryByRole("dialog", {
        name: /Permanently delete 2 gateways\?/u,
      }),
    ).toBeNull();
    // Cancelling leaves the selection unchanged.
    expect(screen.getByText("2 selected")).toBeTruthy();
  });

  // Verifies: WEB-UIEX-08.06, WEB-UIEX-08.09
  it("deletes selected gateways, refreshes the list, and reports accepted teardown", async () => {
    const user = userEvent.setup();
    listGatewaysMock
      .mockResolvedValueOnce({
        items: [
          { ...gatewayResponse("gw-a", "gw-a"), canDelete: true },
          { ...gatewayResponse("gw-b", "gw-b"), canDelete: true },
        ],
        page: 1,
        size: 20,
        total: 2,
      })
      .mockResolvedValue({ items: [], page: 1, size: 20, total: 0 });
    renderPage(GatewaysPage);
    await screen.findByRole("link", { name: "gw-a" });

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-b" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Delete 2 selected gateways" }),
    );
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );

    await waitFor(() => {
      expect(deleteGatewayMock).toHaveBeenCalledWith("gw-a");
    });
    expect(deleteGatewayMock).toHaveBeenCalledWith("gw-b");

    // An accepted deletion is reported as teardown-in-progress, never completed
    // cleanup (WEB-UIEX-08.09).
    expect(
      await screen.findByText("2 gateway deletions accepted"),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "gw-a: deletion accepted; resource teardown in progress.",
      ),
    ).toBeTruthy();
    // The authoritative list refetches after the requests complete.
    await waitFor(() => {
      expect(listGatewaysMock.mock.calls.length).toBeGreaterThanOrEqual(2);
    });
  });

  // Verifies: WEB-UIEX-08.06
  it("clamps to the last page after a bulk delete empties a later page", async () => {
    const user = userEvent.setup();
    // 21 gateways over a page size of 20: page 2 holds exactly one row. The
    // mocked server shrinks the total as deletions are accepted so, once that
    // single row is deleted, page 2 no longer exists.
    let total = 21;
    listGatewaysMock.mockImplementation(
      (request: { page: number; size: number }) => {
        const start = (request.page - 1) * request.size;
        const count = Math.max(0, Math.min(request.size, total - start));
        return Promise.resolve({
          items: Array.from({ length: count }, (_unused, index) => ({
            ...gatewayResponse(
              `gw-${String(request.page)}-${String(index)}`,
              `gw-${String(request.page)}-${String(index)}`,
            ),
            canDelete: true,
          })),
          page: request.page,
          size: request.size,
          total,
        });
      },
    );
    deleteGatewayMock.mockImplementation(() => {
      total -= 1;
      return Promise.resolve();
    });
    renderPage(GatewaysPage);

    await screen.findByRole("link", { name: "gw-1-0" });
    const nextPageButton = screen.getAllByRole("button", {
      name: "Go to next page",
    })[0];
    expect(nextPageButton).toBeTruthy();
    if (!nextPageButton) {
      throw new Error("Expected the next-page button");
    }
    await user.click(nextPageButton);
    await screen.findByRole("link", { name: "gw-2-0" });

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-2-0" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Delete 1 selected gateway" }),
    );
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );

    // The now-empty page 2 is clamped back to the last non-empty page rather
    // than left showing an empty later page (WEB-UIEX-08.06).
    expect(await screen.findByRole("link", { name: "gw-1-0" })).toBeTruthy();
    await waitFor(() => {
      expect(listGatewaysMock).toHaveBeenLastCalledWith(
        expect.objectContaining({ page: 1 }),
        expect.any(AbortSignal),
      );
    });
  });

  // Verifies: WEB-UIEX-08.07, WEB-UIEX-08.08
  it("retains failed deletions for retry without resubmitting the accepted ones", async () => {
    const user = userEvent.setup();
    let gbCalls = 0;
    deleteGatewayMock.mockImplementation((id: string) => {
      if (id === "gw-b") {
        gbCalls += 1;
        return gbCalls === 1
          ? Promise.reject(new Error("rejected"))
          : Promise.resolve();
      }
      return Promise.resolve();
    });
    listGatewaysMock.mockResolvedValue({
      items: [
        { ...gatewayResponse("gw-a", "gw-a"), canDelete: true },
        { ...gatewayResponse("gw-b", "gw-b"), canDelete: true },
      ],
      page: 1,
      size: 20,
      total: 2,
    });
    renderPage(GatewaysPage);
    await screen.findByRole("link", { name: "gw-a" });

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-b" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Delete 2 selected gateways" }),
    );
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );

    expect(
      await screen.findByText("1 of 2 gateway deletions failed"),
    ).toBeTruthy();
    // The failed gateway stays selected so it can be retried; the accepted one is
    // dropped from the selection (WEB-UIEX-08.07).
    expect(screen.getByText("1 selected")).toBeTruthy();
    expect(deleteGatewayMock).toHaveBeenCalledTimes(2);

    await user.click(
      screen.getByRole("button", { name: "Retry failed deletions" }),
    );
    await waitFor(() => {
      expect(deleteGatewayMock).toHaveBeenCalledTimes(3);
    });
    // Only the failed gateway is resubmitted; the accepted one is not.
    expect(gbCalls).toBe(2);
    expect(
      deleteGatewayMock.mock.calls.filter(([id]) => id === "gw-a"),
    ).toHaveLength(1);
    expect(await screen.findByText("1 gateway deletion accepted")).toBeTruthy();
  });

  // Verifies: WEB-UIEX-08.07
  it("keeps a busy indicator visible while a retry is in flight", async () => {
    const user = userEvent.setup();
    let resolveRetry: (() => void) | undefined;
    let gbCalls = 0;
    deleteGatewayMock.mockImplementation((id: string) => {
      if (id === "gw-b") {
        gbCalls += 1;
        if (gbCalls === 1) {
          return Promise.reject(new Error("rejected"));
        }
        return new Promise<void>((resolve) => {
          resolveRetry = resolve;
        });
      }
      return Promise.resolve();
    });
    listGatewaysMock.mockResolvedValue({
      items: [
        { ...gatewayResponse("gw-a", "gw-a"), canDelete: true },
        { ...gatewayResponse("gw-b", "gw-b"), canDelete: true },
      ],
      page: 1,
      size: 20,
      total: 2,
    });
    renderPage(GatewaysPage);
    await screen.findByRole("link", { name: "gw-a" });

    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-a" }),
    );
    await user.click(
      screen.getByRole("checkbox", { name: "Select gateway gw-b" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Delete 2 selected gateways" }),
    );
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );

    await user.click(
      await screen.findByRole("button", { name: "Retry failed deletions" }),
    );

    // While the retry runs the results banner stays mounted, shows progress, and
    // the retry action is disabled so it cannot be resubmitted.
    expect(await screen.findByText("Retrying failed deletions")).toBeTruthy();
    const retryButton = screen.getByRole<HTMLButtonElement>("button", {
      name: "Retry failed deletions",
    });
    expect(retryButton.disabled).toBe(true);

    resolveRetry?.();
    expect(await screen.findByText("1 gateway deletion accepted")).toBeTruthy();
  });

  // Verifies: WEB-GLIS-02.06
  it("marks a platform service account creator in the Created by column", () => {
    renderPage(
      () => (
        <GatewaysPage
          gateways={[
            {
              ...previewGateway,
              createdBy: "fleet-bot",
              createdByServiceAccountId: "35GtY7",
              id: "research-gateway",
              name: "research-gateway",
            },
            {
              ...previewGateway,
              createdBy: "alice",
              id: "gw-a",
              name: "gw-a",
            },
          ]}
        />
      ),
      { isPlatformAdmin: true },
    );

    const accountRow = screen.getByRole("row", { name: /research-gateway/u });
    expect(within(accountRow).getByText("fleet-bot")).toBeTruthy();
    expect(within(accountRow).getByText("Service account")).toBeTruthy();
    expect(within(accountRow).queryByRole("link", { name: "fleet-bot" })).toBe(
      null,
    );
    const personRow = screen.getByRole("row", { name: /gw-a/u });
    expect(within(personRow).getByText("alice")).toBeTruthy();
    expect(within(personRow).queryByText("Service account")).toBeNull();
  });

  // Verifies: WEB-GLIS-09.05
  it("shows Created on the Overview card with the same date, time, and time zone as the list", () => {
    const createdAt = "2026-12-17T04:35:25Z";
    renderPage(
      () => (
        <GatewayPage
          gateway={{
            ...gatewayResponse("gateway-1", "Team gateway"),
            createdAt,
          }}
          gatewayId="gateway-1"
        />
      ),
      undefined,
      { locale: "en-US", timeZone: "America/New_York" },
    );

    expect(normalizeSpaces(descriptionValue("Created"))).toBe(
      "Dec 16, 2026, 11:35:25 PM EST",
    );
    const createdTerm = Array.from(document.querySelectorAll("dt")).find(
      (element) => element.textContent === "Created",
    );
    expect(
      createdTerm?.nextElementSibling
        ?.querySelector("time")
        ?.getAttribute("datetime"),
    ).toBe(createdAt);
  });

  // Verifies: WEB-GLIS-09.04
  it("marks a platform service account creator on the Overview card", () => {
    const page = renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          createdBy: "fleet-bot",
          createdByServiceAccountId: "35GtY7",
        }}
        gatewayId="gateway-1"
      />
    ));
    expect(screen.getByText("fleet-bot")).toBeTruthy();
    expect(screen.getByText("Service account")).toBeTruthy();
    page.unmount();

    renderPage(() => (
      <GatewayPage
        gateway={{
          ...gatewayResponse("gateway-1", "Team gateway"),
          createdByServiceAccountId: "35GtY7",
        }}
        gatewayId="gateway-1"
      />
    ));
    expect(descriptionValue("Created by")).toBe("Unknown");
    expect(screen.queryByText("Service account")).toBeNull();
  });

  // Verifies: WEB-GLIS-28.01, WEB-GLIS-28.02, WEB-GLIS-28.03
  it("names gateway service accounts and links to platform service accounts", async () => {
    mockServiceAccountCollection();
    renderPage(() => (
      <GatewayPage
        activeTab="service-accounts"
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));

    expect(
      screen.getByRole("tab", {
        name: "Gateway service accounts",
        selected: true,
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("heading", { name: "Gateway service accounts" }),
    ).toBeTruthy();
    expect(screen.getByText(/work only with this gateway/u)).toBeTruthy();
    const link = screen.getByRole("link", { name: "platform service account" });
    expect(link.getAttribute("href")).toBe("/platform-service-accounts");
    expect(await findToolbarServiceAccountCreate()).toBeTruthy();
    expect(await screen.findByText("No gateway service accounts")).toBeTruthy();
  });

  // Verifies: WEB-GLIS-28.04
  it("opens the renamed tab from an existing ?tab=service-accounts link", () => {
    mockServiceAccountCollection();
    renderPage(() => (
      <GatewayPage
        activeTab={toGatewayDetailTab("service-accounts")}
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
      />
    ));

    expect(
      screen.getByRole("tab", {
        name: "Gateway service accounts",
        selected: true,
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-GLIS-12.01
  it("points the automation card to the Gateway service accounts tab", async () => {
    const user = userEvent.setup();
    const onTabChange = vi.fn();
    renderPage(() => (
      <GatewayPage
        activeTab="connection"
        gateway={gatewayResponse("gateway-1", "Team gateway")}
        gatewayId="gateway-1"
        onTabChange={onTabChange}
      />
    ));

    expect(
      screen.getByText(
        "CI/CD pipelines and bots should use gateway service accounts.",
      ),
    ).toBeTruthy();
    await user.click(
      screen.getByRole("button", { name: "View gateway service accounts" }),
    );
    expect(onTabChange).toHaveBeenCalledWith("service-accounts");
  });
});
