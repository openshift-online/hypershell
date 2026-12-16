import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  buildGatewaySelectCommand,
  GatewayOperationError,
  toGatewayConnection,
  type GatewayOperations,
  type GatewayRecord,
} from "@openshift-online/hypershell-gateway-management-ui";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type Mock,
  type MockInstance,
} from "vitest";

import { runbookPlacementCandidates } from "../../application/docs/runbook-placement";
import { analyzeCommandLine } from "../../application/terminal/hsctl-command-line";
import { pastedTextAsOneLine } from "../../application/terminal/line-editing";
import { englishMessages } from "../../i18n/catalog";

const terminal = vi.hoisted(() => {
  const entries: {
    command: string;
    finished?: number;
    id: string;
    lines: string[];
  }[] = [];
  return {
    entries,
    open: vi.fn(),
    startRunbookEntry: vi.fn((command: string) => {
      const entry = {
        command,
        id: `entry-${String(entries.length + 1)}`,
        lines: [] as string[],
        finished: undefined as number | undefined,
      };
      entries.push(entry);
      return {
        appendOutput: (lines: readonly string[]) => {
          entry.lines.push(...lines);
        },
        entryId: entry.id,
        finish: ({ exitCode }: { exitCode: number }) => {
          entry.finished = exitCode;
        },
      };
    }),
  };
});

const facts = vi.hoisted(() => ({
  pageViewed: vi.fn(),
  runbookStepRun: vi.fn(),
  signInPromptShown: vi.fn(),
}));

vi.mock("../terminal/terminal-context", () => ({
  useTerminal: () => ({
    close: vi.fn(),
    isOpen: false,
    open: terminal.open,
    startRunbookEntry: terminal.startRunbookEntry,
    toggle: vi.fn(),
  }),
}));

vi.mock("../../composition/docs-composition", () => ({
  createDocsGatewayNameGenerator: () => () => "calm-river-1a2b",
  docsFacts: facts,
  docsGatewayOperations: {},
}));

const { RunbookPage } = await import("./runbook-page");

/** Highlighted commands split into spans; match a whole code element. */
function codeContaining(text: string): HTMLElement[] {
  return screen.getAllByText(
    (_content, element) =>
      element?.tagName === "CODE" && element.textContent.includes(text),
  );
}
const runbookGatewayStep = await import("./runbook-gateway-step");
const { RunbookGatewayStep } = runbookGatewayStep;

const runningGateway: GatewayRecord = {
  clusterId: "cluster-1",
  externalDns: "gw-team.apps.example.com",
  gatewayVersion: "v0.0.120",
  id: "gw-1",
  name: "calm-river-1a2b",
  namespace: "openshell",
  oidcAudience: "openshell-api",
  oidcClientId: "openshell-cli",
  oidcIssuer: "https://issuer.example.com/realms/openshell",
  phase: "Running",
  status: "Ready",
};

type FakeOperations = Record<
  | "getGateway"
  | "getGatewayPlacementAvailability"
  | "getGatewayPlacements"
  | "listGateways"
  | "provisionGateway",
  Mock
>;

function fakeOperations(
  overrides: Partial<FakeOperations> = {},
): FakeOperations {
  return {
    getGateway: vi.fn(() => Promise.resolve(runningGateway)),
    getGatewayPlacementAvailability: vi.fn(() =>
      Promise.resolve({
        placements: [
          { available: false, selector: ["provider/kind"] },
          { available: true, selector: ["network/public", "provider/ibm"] },
          { available: true, selector: ["network/public", "provider/aws"] },
          { available: true, selector: ["network/vpn", "provider/aws"] },
        ],
      }),
    ),
    getGatewayPlacements: vi.fn(() => Promise.resolve([])),
    listGateways: vi.fn(() =>
      Promise.resolve({ items: [], page: 1, size: 20, total: 0 }),
    ),
    // The API server places a gateway when it creates it (PLAT-DATA-02), so
    // a new gateway normally has a cluster while it is Pending.
    provisionGateway: vi.fn(({ name }: { name: string }) =>
      Promise.resolve({
        ...runningGateway,
        id: "gw-1",
        name,
        phase: "Pending",
      }),
    ),
    ...overrides,
  };
}

function renderStep(
  fake: FakeOperations,
  {
    runbook = "github-jira",
    session = "signed-in",
    path = "/docs/runbooks/github-jira",
    prefillName,
  }: {
    path?: string;
    prefillName?: string;
    runbook?: "github-jira" | "gitlab-jira";
    session?: "signed-in" | "signed-out";
  } = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const onGatewayChange = vi.fn();
  const tree = (current: "signed-in" | "signed-out") => (
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[path]}>
          <ol>
            <RunbookGatewayStep
              onGatewayChange={onGatewayChange}
              operations={fake as unknown as GatewayOperations}
              {...(prefillName === undefined ? {} : { prefillName })}
              runbook={runbook}
              session={current}
            />
          </ol>
        </MemoryRouter>
      </QueryClientProvider>
    </IntlProvider>
  );
  const view = render(tree(session));
  return {
    ...view,
    onGatewayChange,
    queryClient,
    setSession: (current: "signed-in" | "signed-out") => {
      view.rerender(tree(current));
    },
  };
}

/** Evaluates the polling decision of the followed gateway detail query. */
function pollIntervalOf(queryClient: QueryClient, gatewayId: string): unknown {
  const query = queryClient
    .getQueryCache()
    .find({ queryKey: ["gateways", "detail", gatewayId] });
  const refetchInterval = query?.observers[0]?.options.refetchInterval;
  return typeof refetchInterval === "function"
    ? refetchInterval(query as never)
    : refetchInterval;
}

async function clickRunWhenEnabled(user: ReturnType<typeof userEvent.setup>) {
  const run = await screen.findByRole("button", { name: "Run" });
  await waitFor(() => {
    expect(run.getAttribute("aria-disabled") === "true").toBe(false);
  });
  await user.click(run);
}

describe("runbook pages", () => {
  let fetchSpy: MockInstance<typeof fetch>;

  beforeEach(() => {
    terminal.entries.length = 0;
    terminal.open.mockClear();
    terminal.startRunbookEntry.mockClear();
    facts.runbookStepRun.mockClear();
    facts.pageViewed.mockClear();
    facts.signInPromptShown.mockClear();
    fetchSpy = vi.spyOn(globalThis, "fetch");
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  // Verifies: WEB-UDOC-03, WEB-UDOC-03.01, WEB-UDOC-04.02
  it("renders every step for a signed-out reader with sign-in links and no API traffic", () => {
    const operations = fakeOperations();
    const queryClient = new QueryClient();
    render(
      <IntlProvider locale="en" messages={englishMessages}>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={["/docs/runbooks/github-jira"]}>
            <RunbookPage runbook="github-jira" session="signed-out" />
          </MemoryRouter>
        </QueryClientProvider>
      </IntlProvider>,
    );

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "GitHub and Jira sandbox",
      }),
    ).toBeTruthy();
    // The runbook shows a breadcrumb to the docs home.
    const breadcrumb = within(
      screen.getByRole("navigation", { name: "Breadcrumb" }),
    );
    expect(
      breadcrumb
        .getByRole("link", { name: "Documentation" })
        .getAttribute("href"),
    ).toBe("/docs");
    const current = breadcrumb.getByText("GitHub and Jira sandbox");
    expect(current.closest("a")).toBeNull();
    expect(current.getAttribute("aria-current")).toBe("page");
    const steps = within(screen.getByRole("list", { name: "Steps" }));
    expect(steps.getAllByRole("listitem")).toHaveLength(3);
    expect(
      screen
        .getByRole("link", { name: "Log in to run this step here" })
        .getAttribute("href"),
    ).toBe("/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira");
    expect(screen.queryByRole("button", { name: "Run" })).toBeNull();
    expect(screen.getByText("Create the providers")).toBeTruthy();
    expect(operations.listGateways).not.toHaveBeenCalled();
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(facts.signInPromptShown).toHaveBeenCalledWith(
      "/docs/runbooks/github-jira",
    );
    expect(facts.pageViewed).toHaveBeenCalledWith(
      "/docs/runbooks/github-jira",
      "signed-out",
    );
  });

  // Verifies: WEB-UDOC-03.02
  it("keeps the docs path and query as the sign-in return_to", () => {
    renderStep(fakeOperations(), {
      path: "/docs/runbooks/github-jira?name=team-gateway",
      session: "signed-out",
    });

    expect(
      screen
        .getByRole("link", { name: "Log in to run this step here" })
        .getAttribute("href"),
    ).toBe(
      "/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira%3Fname%3Dteam-gateway",
    );
  });

  // Verifies: WEB-UDOC-05, WEB-UDOC-05.01
  it("prefills the gateway name without sending a create request", async () => {
    const operations = fakeOperations();
    renderStep(operations, { prefillName: "team-gateway" });

    expect(
      screen.getByLabelText<HTMLInputElement>(/New gateway name/u).value,
    ).toBe("team-gateway");
    await screen.findByText(
      "A new gateway will run on IBM Cloud with public internet access.",
    );
    expect(operations.provisionGateway).not.toHaveBeenCalled();
    expect(codeContaining("--name team-gateway").length).toBeGreaterThan(0);
  });

  // Verifies: WEB-UDOC-05.02, WEB-UDOC-06, WEB-UDOC-11.01
  it("creates the gateway on Run, follows it to Running, and demotes Run", async () => {
    const user = userEvent.setup();
    let phase = "Pending";
    const operations = fakeOperations({
      getGateway: vi.fn(() =>
        Promise.resolve({
          ...runningGateway,
          name: "team-gateway",
          phase,
        }),
      ),
    });
    const { queryClient } = renderStep(operations, {
      prefillName: "team-gateway",
    });

    const run = await screen.findByRole("button", { name: "Run" });
    await waitFor(() => {
      expect(run.getAttribute("aria-disabled") === "true").toBe(false);
    });
    run.focus();
    await user.click(run);

    await waitFor(() => {
      expect(operations.provisionGateway).toHaveBeenCalledWith({
        name: "team-gateway",
        placement: {
          excludedSelector: ["runtime/kata"],
          selector: ["network/public", "provider/ibm"],
        },
      });
    });
    expect(await screen.findByText(/Status: Pending/u)).toBeTruthy();
    expect(screen.getByRole("button", { name: /Running/u })).toBeTruthy();

    phase = "Provisioning";
    await act(async () => {
      await queryClient.invalidateQueries({
        queryKey: ["gateways", "detail", "gw-1"],
      });
    });
    expect(await screen.findByText(/Status: Provisioning/u)).toBeTruthy();

    phase = "Running";
    await act(async () => {
      await queryClient.invalidateQueries({
        queryKey: ["gateways", "detail", "gw-1"],
      });
    });
    expect(await screen.findByText(/Status: Running/u)).toBeTruthy();
    expect(
      await screen.findByText("Gateway team-gateway: Running"),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Re-check" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Run" })).toBeNull();

    expect(terminal.entries[0]?.command).toContain(
      "hsctl create gateway \\\n  --name team-gateway",
    );
    expect(terminal.entries[0]?.lines).toContain(
      "Gateway team-gateway created (ID gw-1).",
    );
    expect(terminal.entries[0]?.finished).toBe(0);
    expect(facts.runbookStepRun).toHaveBeenCalledWith("started", {
      action: "create",
      runbook: "github-jira",
    });
    expect(facts.runbookStepRun).toHaveBeenCalledWith("succeeded", {
      action: "create",
      runbook: "github-jira",
    });

    await user.click(screen.getByRole("button", { name: "Open in terminal" }));
    expect(terminal.open).toHaveBeenCalledWith({ entryId: "entry-1" });
  });

  // Verifies: WEB-UDOC-06.03, WEB-PLC-07
  it("ends the run when the new gateway waits for placement and keeps following it", async () => {
    const user = userEvent.setup();
    let record: GatewayRecord = {
      ...runningGateway,
      clusterId: "",
      name: "team-gateway",
      phase: "Pending",
    };
    const operations = fakeOperations({
      getGateway: vi.fn(() => Promise.resolve(record)),
      provisionGateway: vi.fn(() => Promise.resolve(record)),
    });
    const { queryClient } = renderStep(operations, {
      prefillName: "team-gateway",
    });

    await clickRunWhenEnabled(user);

    expect(
      await screen.findByText(/Status: Waiting for placement/u),
    ).toBeTruthy();
    expect(
      await screen.findByText(/No cluster can host this gateway yet/u),
    ).toBeTruthy();
    // The run ends, so the reader can choose a different gateway.
    await waitFor(() => {
      expect(
        screen
          .getByRole("combobox", { name: "Gateway" })
          .hasAttribute("disabled"),
      ).toBe(false);
    });
    expect(screen.queryByRole("button", { name: /Running/u })).toBeNull();
    expect(screen.getByRole("button", { name: "Run" })).toBeTruthy();
    expect(terminal.entries[0]?.finished).toBe(1);
    expect(facts.runbookStepRun).toHaveBeenCalledWith("failed", {
      action: "create",
      failureKind: "unavailable",
      runbook: "github-jira",
    });
    // Polling continues while the gateway waits.
    expect(pollIntervalOf(queryClient, "gw-1")).toBeGreaterThan(0);

    record = { ...runningGateway, name: "team-gateway" };
    await act(async () => {
      await queryClient.invalidateQueries({
        queryKey: ["gateways", "detail", "gw-1"],
      });
    });
    expect(await screen.findByText(/Status: Running/u)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Re-check" })).toBeTruthy();
  });

  // Verifies: WEB-UDOC-06.04, WEB-UDOC-03
  it("offers sign-in when the session expires during background polling", async () => {
    const user = userEvent.setup();
    let expired = false;
    const provisioning: GatewayRecord = {
      ...runningGateway,
      name: "team-gateway",
      phase: "Provisioning",
    };
    const operations = fakeOperations({
      getGateway: vi.fn(() =>
        expired
          ? Promise.reject(new GatewayOperationError("denied"))
          : Promise.resolve(provisioning),
      ),
      provisionGateway: vi.fn(() => Promise.resolve(provisioning)),
    });
    const { queryClient, setSession } = renderStep(operations, {
      prefillName: "team-gateway",
    });
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    await clickRunWhenEnabled(user);
    expect(await screen.findByText(/Status: Provisioning/u)).toBeTruthy();
    expect(pollIntervalOf(queryClient, "gw-1")).toBeGreaterThan(0);

    // The next poll gets a 401.
    expired = true;
    await act(async () => {
      await queryClient.refetchQueries({
        queryKey: ["gateways", "detail", "gw-1"],
      });
    });

    expect(
      await screen.findByText(
        "Failed: you don't have permission to do this. Ask a gateway owner for access, or ask a platform administrator for help.",
      ),
    ).toBeTruthy();
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["session"] });
    expect(terminal.entries[0]?.finished).toBe(1);
    expect(facts.runbookStepRun).toHaveBeenCalledWith("failed", {
      action: "create",
      failureKind: "denied",
      runbook: "github-jira",
    });
    // Polling stops while the query has an error.
    expect(pollIntervalOf(queryClient, "gw-1")).toBe(false);

    // The re-read session reports the reader signed out.
    setSession("signed-out");
    const signIn = screen.getByRole("link", {
      name: "Log in to run this step here",
    });
    expect(signIn.getAttribute("href")).toBe(
      "/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira",
    );
    expect(screen.getByText("Your console session expired.")).toBeTruthy();
  });

  // Verifies: WEB-TERM-07.01
  it("starts the step over when the followed gateway is deleted elsewhere", async () => {
    const user = userEvent.setup();
    let deleted = false;
    const operations = fakeOperations({
      getGateway: vi.fn(() =>
        deleted
          ? Promise.reject(new GatewayOperationError("not-found"))
          : Promise.resolve({ ...runningGateway, name: "team-gateway" }),
      ),
    });
    const { onGatewayChange, queryClient } = renderStep(operations, {
      prefillName: "team-gateway",
    });

    const run = await screen.findByRole("button", { name: "Run" });
    await waitFor(() => {
      expect(run.getAttribute("aria-disabled") === "true").toBe(false);
    });
    await user.click(run);
    expect(
      await screen.findByRole("button", { name: "Re-check" }),
    ).toBeTruthy();
    expect(onGatewayChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ id: "gw-1", phase: "Running" }),
    );

    // A terminal delete invalidates the gateway queries (WEB-TERM-07); the
    // refetch answers not found, and the runbook must not keep the old record.
    deleted = true;
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["gateways"] });
    });

    expect(await screen.findByRole("button", { name: "Run" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Re-check" })).toBeNull();
    expect(screen.queryByText(/Status: Running/u)).toBeNull();
    expect(onGatewayChange).toHaveBeenLastCalledWith(undefined);
  });

  // Verifies: WEB-UDOC-06.02
  it("shows the Connection tab gateway command once the gateway runs", async () => {
    const user = userEvent.setup();
    const operations = fakeOperations({
      listGateways: vi.fn(() =>
        Promise.resolve({
          items: [runningGateway],
          page: 1,
          size: 20,
          total: 1,
        }),
      ),
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { RunbookPageSurface } = await import("./runbook-page");
    function Page() {
      return (
        <RunbookPageSurface
          gateway={runningGateway}
          runbook="github-jira"
          step1={null}
        />
      );
    }
    render(
      <IntlProvider locale="en" messages={englishMessages}>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter>
            <Page />
          </MemoryRouter>
        </QueryClientProvider>
      </IntlProvider>,
    );

    const expected = buildGatewaySelectCommand(
      toGatewayConnection(runningGateway),
    );
    expect(expected).toContain("openshell gateway add");
    const blocks = codeContaining("openshell gateway add");
    expect(blocks[0]?.textContent).toBe(expected);
    expect(codeContaining("-g calm-river-1a2b").length).toBeGreaterThan(0);
    expect(operations.listGateways).not.toHaveBeenCalled();
    void user;
  });

  // Verifies: WEB-UDOC-06.01
  it("disables Run and explains when no public placement is available", async () => {
    const operations = fakeOperations({
      getGatewayPlacementAvailability: vi.fn(() =>
        Promise.resolve({
          placements: [
            { available: false, selector: ["provider/kind"] },
            {
              available: false,
              reason: "no-eligible-cluster" as const,
              selector: ["network/public", "provider/ibm"],
            },
            {
              available: false,
              reason: "no-eligible-cluster" as const,
              selector: ["network/public", "provider/aws"],
            },
          ],
        }),
      ),
    });
    renderStep(operations);

    expect(
      await screen.findByText(/No public placement is currently available/u),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("button", { name: "Run" })
        .getAttribute("aria-disabled") === "true",
    ).toBe(true);
    expect(operations.getGatewayPlacementAvailability).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-UDOC-07, WEB-UDOC-07.01
  it("shows why Red Hat VPN placement is unavailable", async () => {
    const operations = fakeOperations({
      getGatewayPlacementAvailability: vi.fn(() =>
        Promise.resolve({
          placements: [
            {
              available: false,
              reason: "no-eligible-cluster" as const,
              selector: ["network/vpn", "provider/aws"],
            },
          ],
        }),
      ),
    });
    renderStep(operations, {
      path: "/docs/runbooks/gitlab-jira",
      runbook: "gitlab-jira",
    });

    expect(
      await screen.findByText(/Red Hat VPN placement is unavailable/u),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("button", { name: "Run" })
        .getAttribute("aria-disabled") === "true",
    ).toBe(true);
    expect(operations.getGatewayPlacementAvailability).toHaveBeenCalledWith(
      [["network/vpn", "provider/aws"]],
      expect.anything(),
    );
  });

  // Verifies: WEB-UDOC-07
  it("offers only gateways on a Red Hat VPN cluster in the GitLab runbook", async () => {
    const operations = fakeOperations({
      getGatewayPlacements: vi.fn(() =>
        Promise.resolve([
          { capabilities: ["network/vpn"], id: "vpn-cluster", name: "vpn" },
          {
            capabilities: ["network/public"],
            id: "public-cluster",
            name: "public",
          },
        ]),
      ),
      listGateways: vi.fn(() =>
        Promise.resolve({
          items: [
            {
              ...runningGateway,
              clusterId: "vpn-cluster",
              id: "a",
              name: "vpn-gw",
            },
            {
              ...runningGateway,
              clusterId: "public-cluster",
              id: "b",
              name: "public-gw",
            },
          ],
          page: 1,
          size: 20,
          total: 2,
        }),
      ),
    });
    renderStep(operations, {
      path: "/docs/runbooks/gitlab-jira",
      runbook: "gitlab-jira",
    });

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(
        within(choice)
          .getAllByRole("option")
          .map((option) => option.textContent),
      ).toEqual(["Create a new gateway", "vpn-gw"]);
    });
  });

  // Verifies: WEB-UDOC-06
  it("checks an existing gateway and reports its status", async () => {
    const user = userEvent.setup();
    const operations = fakeOperations({
      listGateways: vi.fn(() =>
        Promise.resolve({
          items: [runningGateway],
          page: 1,
          size: 20,
          total: 1,
        }),
      ),
    });
    const { onGatewayChange } = renderStep(operations);

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(2);
    });
    await user.selectOptions(choice, "gw-1");
    expect(codeContaining("hsctl get gateway gw-1").length).toBeGreaterThan(0);
    await user.click(screen.getByRole("button", { name: "Run" }));

    expect(await screen.findByText(/Status: Running/u)).toBeTruthy();
    expect(operations.provisionGateway).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(onGatewayChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ id: "gw-1" }),
      );
    });

    await user.click(screen.getByRole("button", { name: "Re-check" }));
    await waitFor(() => {
      expect(facts.runbookStepRun).toHaveBeenCalledWith("succeeded", {
        action: "recheck",
        runbook: "github-jira",
      });
    });
  });

  // Verifies: WEB-UDOC-06
  it("ends a check of a gateway that is still provisioning and follows a new choice", async () => {
    const user = userEvent.setup();
    const provisioning = {
      ...runningGateway,
      id: "gw-2",
      name: "second-gateway",
      phase: "Provisioning",
    };
    const fake = fakeOperations({
      getGateway: vi.fn((id: string) =>
        Promise.resolve(id === "gw-2" ? provisioning : runningGateway),
      ),
      listGateways: vi.fn(() =>
        Promise.resolve({
          items: [runningGateway, provisioning],
          page: 1,
          size: 20,
          total: 2,
        }),
      ),
    });
    const { onGatewayChange } = renderStep(fake);

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(3);
    });
    await user.selectOptions(choice, "gw-2");
    await user.click(screen.getByRole("button", { name: "Run" }));

    expect(await screen.findByText(/Status: Provisioning/u)).toBeTruthy();
    // The check ends, so the reader can choose again.
    await waitFor(() => {
      expect(
        screen
          .getByRole("combobox", { name: "Gateway" })
          .hasAttribute("disabled"),
      ).toBe(false);
    });
    expect(terminal.entries.at(-1)?.finished).toBe(0);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Gateway" }),
      "gw-1",
    );
    expect(screen.queryByText(/Status: Provisioning/u)).toBeNull();
    await waitFor(() => {
      expect(onGatewayChange).toHaveBeenLastCalledWith(undefined);
    });
    await user.click(screen.getByRole("button", { name: "Run" }));
    await waitFor(() => {
      expect(onGatewayChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ id: "gw-1" }),
      );
    });
  });

  // Verifies: WEB-UDOC-06
  it("ends a check of a Failed gateway as failed", async () => {
    const user = userEvent.setup();
    const broken: GatewayRecord = {
      ...runningGateway,
      id: "gw-3",
      name: "broken-gateway",
      phase: "Failed",
    };
    const fake = fakeOperations({
      getGateway: vi.fn(() => Promise.resolve(broken)),
      listGateways: vi.fn(() =>
        Promise.resolve({ items: [broken], page: 1, size: 20, total: 1 }),
      ),
    });
    renderStep(fake);

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(2);
    });
    await user.selectOptions(choice, "gw-3");
    await user.click(screen.getByRole("button", { name: "Run" }));

    expect(await screen.findByText(/Status: Failed/u)).toBeTruthy();
    await waitFor(() => {
      expect(terminal.entries.at(-1)?.finished).toBe(1);
    });
    expect(facts.runbookStepRun).toHaveBeenCalledWith("failed", {
      action: "check",
      failureKind: "unavailable",
      runbook: "github-jira",
    });
    expect(facts.runbookStepRun).not.toHaveBeenCalledWith(
      "succeeded",
      expect.anything(),
    );
  });

  // Verifies: WEB-UDOC-03, WEB-UDOC-05
  it("reports a failed create and re-reads the session after a denial", async () => {
    const user = userEvent.setup();
    const operations = fakeOperations({
      provisionGateway: vi.fn(() =>
        Promise.reject(new GatewayOperationError("denied")),
      ),
    });
    const { queryClient } = renderStep(operations, {
      prefillName: "team-gateway",
    });
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    const run = await screen.findByRole("button", { name: "Run" });
    await waitFor(() => {
      expect(run.getAttribute("aria-disabled") === "true").toBe(false);
    });
    await user.click(run);

    expect(
      await screen.findByText(
        "Failed: you don't have permission to do this. Ask a gateway owner for access, or ask a platform administrator for help.",
      ),
    ).toBeTruthy();
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["session"] });
    expect(terminal.entries[0]?.finished).toBe(1);
    expect(facts.runbookStepRun).toHaveBeenCalledWith("failed", {
      action: "create",
      failureKind: "denied",
      runbook: "github-jira",
    });
  });

  // Verifies: WEB-UDOC-03, WEB-UDOC-03.03
  it.each([
    [
      "gateway list",
      "github-jira" as const,
      {
        listGateways: vi.fn(() =>
          Promise.reject(new GatewayOperationError("denied")),
        ),
      },
    ],
    [
      "placement availability",
      "github-jira" as const,
      {
        getGatewayPlacementAvailability: vi.fn(() =>
          Promise.reject(new GatewayOperationError("denied")),
        ),
      },
    ],
    [
      "cluster placements",
      "gitlab-jira" as const,
      {
        getGatewayPlacements: vi.fn(() =>
          Promise.reject(new GatewayOperationError("denied")),
        ),
        listGateways: vi.fn(() =>
          Promise.resolve({
            items: [{ ...runningGateway, clusterId: "vpn-cluster" }],
            page: 1,
            size: 20,
            total: 1,
          }),
        ),
      },
    ],
  ])(
    "offers sign-in when the %s request on page load is denied",
    async (_label, runbook, overrides) => {
      const operations = fakeOperations(overrides);
      const path = `/docs/runbooks/${runbook}`;
      const { queryClient, setSession } = renderStep(operations, {
        path,
        runbook,
      });
      const invalidate = vi.spyOn(queryClient, "invalidateQueries");

      // The session resource said signed in, but the API proxy could not
      // refresh the token, so the read is denied and the session is read again.
      await waitFor(() => {
        expect(invalidate).toHaveBeenCalledWith({ queryKey: ["session"] });
      });

      // The re-read session reports the reader signed out.
      setSession("signed-out");
      const signIn = screen.getByRole("link", {
        name: "Log in to run this step here",
      });
      expect(signIn.getAttribute("href")).toBe(
        `/auth/login?return_to=${encodeURIComponent(path)}`,
      );
      expect(screen.getByText("Your console session expired.")).toBeTruthy();
      expect(screen.queryByRole("button", { name: "Run" })).toBeNull();
    },
  );

  // Verifies: WEB-UDOC-03
  it("does not re-read the session when a page load read fails for another reason", async () => {
    const operations = fakeOperations({
      getGatewayPlacementAvailability: vi.fn(() =>
        Promise.reject(new GatewayOperationError("unavailable")),
      ),
    });
    const { queryClient } = renderStep(operations);
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    expect(
      await screen.findByText(
        "Couldn't check placement availability. Try again in a moment.",
      ),
    ).toBeTruthy();
    expect(invalidate).not.toHaveBeenCalledWith({ queryKey: ["session"] });
  });

  // Verifies: WEB-TERM-07.03
  it("falls back to a new gateway when a selected gateway is deleted before it runs", async () => {
    const user = userEvent.setup();
    let deleted = false;
    const operations = fakeOperations({
      listGateways: vi.fn(() =>
        Promise.resolve(
          deleted
            ? { items: [], page: 1, size: 20, total: 0 }
            : { items: [runningGateway], page: 1, size: 20, total: 1 },
        ),
      ),
    });
    const { queryClient } = renderStep(operations, {
      prefillName: "team-gateway",
    });

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(2);
    });
    await user.selectOptions(choice, "gw-1");
    expect(codeContaining("hsctl get gateway gw-1").length).toBeGreaterThan(0);

    // The reader deletes the gateway in the hsctl terminal, which invalidates
    // the gateway queries.
    deleted = true;
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["gateways"] });
    });

    await waitFor(() => {
      expect(
        screen.getByRole<HTMLSelectElement>("combobox", { name: "Gateway" })
          .value,
      ).toBe("__new__");
    });
    expect(codeContaining("hsctl create gateway").length).toBeGreaterThan(0);
    expect(
      screen.queryAllByText(
        (_content, element) =>
          element?.tagName === "CODE" &&
          element.textContent.includes("hsctl get gateway gw-1"),
      ),
    ).toHaveLength(0);

    await clickRunWhenEnabled(user);
    await waitFor(() => {
      expect(operations.provisionGateway).toHaveBeenCalledWith(
        expect.objectContaining({ name: "team-gateway" }),
      );
    });
    expect(facts.runbookStepRun).toHaveBeenCalledWith("started", {
      action: "create",
      runbook: "github-jira",
    });
    expect(facts.runbookStepRun).not.toHaveBeenCalledWith("started", {
      action: "check",
      runbook: "github-jira",
    });
  });

  // Verifies: WEB-TERM-07.03
  it("keeps the new gateway choice while cluster placements reload after a deletion", async () => {
    const user = userEvent.setup();
    const vpnGateway = {
      ...runningGateway,
      clusterId: "vpn-cluster",
      id: "a",
      name: "vpn-gw",
    };
    let items: GatewayRecord[] = [vpnGateway];
    let releasePlacements: () => void = () => undefined;
    const operations = fakeOperations({
      getGatewayPlacements: vi.fn((clusterIds: readonly string[]) => {
        const clusters = clusterIds.map((id) => ({
          capabilities: ["network/vpn"],
          id,
          name: id,
        }));
        return clusterIds.includes("vpn-cluster-2")
          ? new Promise((resolve) => {
              releasePlacements = () => {
                resolve(clusters);
              };
            })
          : Promise.resolve(clusters);
      }),
      listGateways: vi.fn(() =>
        Promise.resolve({ items, page: 1, size: 20, total: items.length }),
      ),
    });
    const { queryClient } = renderStep(operations, {
      path: "/docs/runbooks/gitlab-jira",
      prefillName: "team-gateway",
      runbook: "gitlab-jira",
    });

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(2);
    });
    await user.selectOptions(choice, "a");

    // The reader deletes the gateway in the hsctl terminal.
    items = [];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["gateways"] });
    });
    await waitFor(() => {
      expect(
        screen.getByRole<HTMLSelectElement>("combobox", { name: "Gateway" })
          .value,
      ).toBe("__new__");
    });

    // Later another gateway lands on a new cluster, so the cluster
    // placements load again. The deleted gateway does not come back.
    items = [{ ...vpnGateway, clusterId: "vpn-cluster-2", id: "c" }];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["gateways"] });
    });
    await waitFor(() => {
      expect(operations.getGatewayPlacements).toHaveBeenCalledWith(
        ["vpn-cluster-2"],
        expect.anything(),
      );
    });
    expect(
      screen.getByRole("textbox", { name: "New gateway name" }),
    ).toBeTruthy();

    act(() => {
      releasePlacements();
    });
    await waitFor(() => {
      expect(
        within(screen.getByRole("combobox", { name: "Gateway" }))
          .getAllByRole("option")
          .map((option) => option.getAttribute("value")),
      ).toEqual(["__new__", "c"]);
    });
    expect(
      screen.getByRole<HTMLSelectElement>("combobox", { name: "Gateway" })
        .value,
    ).toBe("__new__");
  });

  // Verifies: WEB-TERM-07.03
  it("keeps a selected VPN gateway when the cluster placement read fails", async () => {
    const user = userEvent.setup();
    const vpnGateway = {
      ...runningGateway,
      clusterId: "vpn-cluster",
      id: "a",
      name: "vpn-gw",
    };
    let items: GatewayRecord[] = [vpnGateway];
    const operations = fakeOperations({
      getGatewayPlacements: vi.fn((clusterIds: readonly string[]) =>
        clusterIds.includes("vpn-cluster-2")
          ? Promise.reject(new GatewayOperationError("unavailable"))
          : Promise.resolve(
              clusterIds.map((id) => ({
                capabilities: ["network/vpn"],
                id,
                name: id,
              })),
            ),
      ),
      listGateways: vi.fn(() =>
        Promise.resolve({ items, page: 1, size: 20, total: items.length }),
      ),
    });
    const { queryClient } = renderStep(operations, {
      path: "/docs/runbooks/gitlab-jira",
      prefillName: "team-gateway",
      runbook: "gitlab-jira",
    });

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(2);
    });
    await user.selectOptions(choice, "a");

    // Another gateway lands on a new cluster, and the cluster placement read
    // for the new set of clusters fails. The selected gateway is not gone.
    items = [
      vpnGateway,
      { ...vpnGateway, clusterId: "vpn-cluster-2", id: "c" },
    ];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["gateways"] });
    });
    expect(
      await screen.findByText(
        "Couldn't load your gateways. You can still create a new one.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByRole<HTMLSelectElement>("combobox", { name: "Gateway" })
        .value,
    ).toBe("a");
    expect(codeContaining("hsctl get gateway a").length).toBeGreaterThan(0);
  });

  // Verifies: WEB-TERM-07.03
  it("keeps the selected gateway as an option when the gateway list refetch fails", async () => {
    const user = userEvent.setup();
    let failing = false;
    const operations = fakeOperations({
      listGateways: vi.fn(() =>
        failing
          ? Promise.reject(new GatewayOperationError("unavailable"))
          : Promise.resolve({
              items: [runningGateway],
              page: 1,
              size: 20,
              total: 1,
            }),
      ),
    });
    const { queryClient } = renderStep(operations, {
      prefillName: "team-gateway",
    });

    const choice = await screen.findByRole("combobox", { name: "Gateway" });
    await waitFor(() => {
      expect(within(choice).getAllByRole("option")).toHaveLength(2);
    });
    await user.selectOptions(choice, "gw-1");

    failing = true;
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["gateways"] });
    });
    expect(
      await screen.findByText(
        "Couldn't load your gateways. You can still create a new one.",
      ),
    ).toBeTruthy();
    const select = screen.getByRole<HTMLSelectElement>("combobox", {
      name: "Gateway",
    });
    // The select, the command, and Run agree on the selected gateway.
    expect(
      within(select)
        .getAllByRole("option")
        .map((option) => option.getAttribute("value")),
    ).toEqual(["__new__", "gw-1"]);
    expect(select.value).toBe("gw-1");
    expect(codeContaining("hsctl get gateway gw-1").length).toBeGreaterThan(0);
  });

  // Verifies: WEB-UDOC-12, WEB-UDOC-12.02
  it("ends the run facts as cancelled when the reader leaves mid-run", async () => {
    const user = userEvent.setup();
    const operations = fakeOperations({
      // The create request never answers, so the run is still active.
      provisionGateway: vi.fn(
        () => new Promise<GatewayRecord>(() => undefined),
      ),
    });
    const { unmount } = renderStep(operations, {
      prefillName: "team-gateway",
    });

    await clickRunWhenEnabled(user);
    await waitFor(() => {
      expect(facts.runbookStepRun).toHaveBeenCalledWith("started", {
        action: "create",
        runbook: "github-jira",
      });
    });

    unmount();

    expect(terminal.entries[0]?.finished).toBe(130);
    expect(facts.runbookStepRun).toHaveBeenLastCalledWith("failed", {
      action: "create",
      failureKind: "cancelled",
      runbook: "github-jira",
    });
    expect(facts.runbookStepRun).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-UDOC-05
  it("blocks Run for an invalid gateway name", async () => {
    const user = userEvent.setup();
    renderStep(fakeOperations(), { prefillName: "team-gateway" });

    const name = screen.getByLabelText(/New gateway name/u);
    await user.clear(name);
    await user.type(name, "Bad Name");

    expect(
      screen.getByText(
        "Use up to 63 lowercase letters, digits, and hyphens, starting with a letter.",
      ),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("button", { name: "Run" })
        .getAttribute("aria-disabled") === "true",
    ).toBe(true);
  });
});

describe("runbook hsctl commands", () => {
  // Verifies: WEB-TERM-04.03
  it("pastes each copied create command into the terminal as written", () => {
    for (const candidate of Object.values(runbookPlacementCandidates).flat()) {
      const copied = runbookGatewayStep.buildCreateGatewayHsctlCommand(
        "docs-gw",
        candidate,
      );
      expect(copied).toContain("\\\n");
      expect(analyzeCommandLine(pastedTextAsOneLine(`${copied}\n`))).toEqual({
        argv: [
          "create",
          "gateway",
          "--name",
          "docs-gw",
          ...candidate.placement.selector.flatMap((label) => [
            "--placement-selector",
            label,
          ]),
          ...(candidate.placement.excludedSelector ?? []).flatMap((label) => [
            "--placement-exclude-selector",
            label,
          ]),
        ],
        hereDocument: null,
        kind: "run",
      });
    }
  });
});
