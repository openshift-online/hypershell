import type { GatewayRecord } from "@openshift-online/hypershell-gateway-management-ui";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { MemoryRouter, Route, Routes } from "react-router";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import { ApplicationShell } from "../shell/application-shell";
import { sessionQueryKey } from "../shell/use-session";
import { DocsHomeSurface } from "./docs-home-page";
import { InstallHsctlSurface } from "./install-hsctl-page";
import { ResourceLimitsSurface } from "./resource-limits-page";
import {
  RunbookGatewayStepView,
  type RunbookGatewayStepViewProps,
} from "./runbook-gateway-step";
import { RunbookPageSurface } from "./runbook-page";
import { ServiceAuthenticationSurface } from "./service-authentication-page";

/*
 * Production docs page states (WEB-UDOC-13). No approved mockup exists yet, so
 * these stories carry the accessibility and visual checks without parity
 * (UIS-VER-10 applies once mockups are added under
 * specs/web-console/mockups/docs/).
 */

/*
 * The docs pages render the same content for every reader; the session only
 * changes the application masthead (a sign-in action in place of the user
 * identity) and the executable cells (WEB-UDOC-03). Page session stories
 * therefore render inside the application shell with a seeded session. A
 * session resource that cannot be read renders as signed out.
 */
type DocsStorySession = "session-error" | "signed-in" | "signed-out";

const signedInSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: ["hypershell-users"],
  user: { name: "Ada Lovelace", preferredUsername: "ada" },
};

const signedOutSession: BrowserSession = {
  authEnabled: true,
  authenticated: false,
  roles: [],
};

function createSessionQueryClient(session: DocsStorySession): QueryClient {
  const queryClient = new QueryClient({
    defaultOptions: {
      mutations: { retry: false },
      queries: { retry: false },
    },
  });
  if (session === "session-error") {
    // The in-flight request is shared with the shell's session query, so the
    // shell sees the failure instead of reading the session resource itself.
    void queryClient.prefetchQuery({
      queryFn: () => Promise.reject(new Error("Session resource unavailable")),
      queryKey: sessionQueryKey,
    });
  } else {
    queryClient.setQueryData(
      sessionQueryKey,
      session === "signed-in" ? signedInSession : signedOutSession,
    );
  }
  return queryClient;
}

function DocsInShell({
  children,
  path,
  session,
}: {
  children: ReactNode;
  path: string;
  session: DocsStorySession;
}) {
  const [queryClient] = useState(() => createSessionQueryClient(session));
  return (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route element={<ApplicationShell />}>
            <Route element={children} path="*" />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>
  );
}

function shellStory(
  path: string,
  session: DocsStorySession,
  page: () => ReactNode,
): Story {
  return {
    parameters: { docsShell: true },
    render: () => (
      <DocsInShell path={path} session={session}>
        {page()}
      </DocsInShell>
    ),
  };
}

const meta = {
  decorators: [
    (Story, context) =>
      context.parameters.docsShell === true ? (
        <Story />
      ) : (
        <MemoryRouter>
          <Story />
        </MemoryRouter>
      ),
  ],
  parameters: { layout: "fullscreen" },
  title: "Production/Docs",
} satisfies Meta;

export default meta;
type Story = StoryObj<typeof meta>;

const runningGateway: GatewayRecord = {
  clusterId: "cluster-1",
  externalDns: "gw-calm-river.apps.example.com",
  gatewayVersion: "v0.0.120",
  id: "6a1f0c2e",
  name: "calm-river-1a2b",
  namespace: "openshell",
  oidcAudience: "openshell-api",
  oidcClientId: "openshell-cli",
  oidcIssuer: "https://sso.example.com/realms/openshell",
  phase: "Running",
  status: "Ready",
};

const ibmPublic = {
  availabilitySelector: ["network/public", "provider/ibm"],
  id: "ibm-public" as const,
  placement: {
    excludedSelector: ["runtime/kata"],
    selector: ["network/public", "provider/ibm"],
  },
};

const createCommand = [
  "hsctl create gateway",
  "--name calm-river-1a2b",
  "--placement-selector network/public",
  "--placement-selector provider/ibm",
  "--placement-exclude-selector runtime/kata",
].join(" \\\n  ");

const idleStep: RunbookGatewayStepViewProps = {
  availability: {
    decision: { candidate: ibmPublic, kind: "available" },
    state: "ready",
  },
  choice: "__new__",
  command: createCommand,
  existingGateways: { gateways: [runningGateway], state: "ready" },
  hasTerminalEntry: false,
  name: "calm-river-1a2b",
  onChoiceChange: () => undefined,
  onNameChange: () => undefined,
  onOpenInTerminal: () => undefined,
  onRecheck: () => undefined,
  onRun: () => undefined,
  output: { failed: false, lines: [] },
  phase: "idle",
  runbook: "github-jira",
  session: "signed-in",
  sessionExpired: false,
  signInHref: "/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira",
};

function runbookStory(
  step: Partial<RunbookGatewayStepViewProps>,
  gateway?: GatewayRecord,
): Story {
  const props = { ...idleStep, ...step };
  return {
    render: () => (
      <RunbookPageSurface
        gateway={gateway}
        runbook={props.runbook}
        step1={<RunbookGatewayStepView {...props} />}
      />
    ),
  };
}

const homePage = () => <DocsHomeSurface />;

export const HomeSignedOut = shellStory("/docs", "signed-out", homePage);

export const HomeSignedIn = shellStory("/docs", "signed-in", homePage);

export const HomeSessionError = shellStory("/docs", "session-error", homePage);

export const RunbookSignedOut = runbookStory({ session: "signed-out" });

export const RunbookIdle = runbookStory({});

export const RunbookRunning = runbookStory({
  hasTerminalEntry: true,
  output: {
    failed: false,
    lines: [
      `$ ${createCommand}`,
      "Creating gateway calm-river-1a2b",
      "Gateway calm-river-1a2b created (ID 6a1f0c2e).",
      "Status: Pending",
      "Status: Provisioning",
    ],
  },
  phase: "running",
  stage: "provisioning",
});

export const RunbookGatewayRunning = runbookStory(
  {
    choice: runningGateway.id,
    command: `hsctl get gateway ${runningGateway.id}`,
    gatewayName: runningGateway.name,
    hasTerminalEntry: true,
    output: {
      failed: false,
      lines: [
        `$ ${createCommand}`,
        "Creating gateway calm-river-1a2b",
        "Gateway calm-river-1a2b created (ID 6a1f0c2e).",
        "Status: Pending",
        "Status: Provisioning",
        "Status: Running",
      ],
    },
    phase: "done",
    stage: "running",
  },
  runningGateway,
);

export const RunbookPlacementUnavailable = runbookStory({
  availability: {
    decision: { kind: "unavailable", reason: "no-eligible-cluster" },
    state: "ready",
  },
});

export const RunbookVpnPlacementUnavailable = runbookStory({
  availability: {
    decision: { kind: "unavailable", reason: "no-eligible-cluster" },
    state: "ready",
  },
  existingGateways: { gateways: [], state: "ready" },
  runbook: "gitlab-jira",
});

export const RunbookFailed = runbookStory({
  hasTerminalEntry: true,
  output: {
    failed: true,
    lines: [
      `$ ${createCommand}`,
      "Creating gateway calm-river-1a2b",
      "Failed: a gateway with this name already exists. Choose another name.",
    ],
  },
  phase: "failed",
});

export const RunbookError = runbookStory({
  availability: { state: "error" },
  existingGateways: { gateways: [], state: "error" },
});

export const InstallWithoutDownloadLocation: Story = {
  render: () => (
    <InstallHsctlSurface
      onOpenTerminal={() => undefined}
      onSelectOs={() => undefined}
      selectedOs="linux"
    />
  ),
};

export const InstallWithDownloadLocation: Story = {
  render: () => (
    <InstallHsctlSurface
      downloadBaseUrl="https://github.com/openshift-online/hypershell/releases/download/release-bundle-20261124T203545000000Z-aa9866485a32d393"
      onOpenTerminal={() => undefined}
      onSelectOs={() => undefined}
      selectedOs="macos"
    />
  ),
};

export const RefusalWithContext: Story = {
  render: () => (
    <ResourceLimitsSurface
      context={{ gateway: "team-a", policy: "sandbox-cpu-limit" }}
    />
  ),
};

export const RefusalWithoutContext: Story = {
  render: () => <ResourceLimitsSurface context={{}} />,
};

const installPath = "/docs/cli/install-hsctl";
const installPage = () => (
  <InstallHsctlSurface
    onOpenTerminal={() => undefined}
    onSelectOs={() => undefined}
    selectedOs="linux"
  />
);

export const InstallSignedOut = shellStory(
  installPath,
  "signed-out",
  installPage,
);

export const InstallSignedIn = shellStory(
  installPath,
  "signed-in",
  installPage,
);

export const InstallSessionError = shellStory(
  installPath,
  "session-error",
  installPage,
);

const refusalPath =
  "/docs/refusals/resource-limits?policy=sandbox-cpu-limit&gateway=team-a";
const refusalPage = () => (
  <ResourceLimitsSurface
    context={{ gateway: "team-a", policy: "sandbox-cpu-limit" }}
  />
);

export const RefusalSignedOut = shellStory(
  refusalPath,
  "signed-out",
  refusalPage,
);

export const RefusalSignedIn = shellStory(
  refusalPath,
  "signed-in",
  refusalPage,
);

export const RefusalSessionError = shellStory(
  refusalPath,
  "session-error",
  refusalPage,
);

/*
 * The sandbox service authentication article is static: it renders the same
 * content for every reader and sends no API request, so it has no error state
 * of its own (WEB-UDOC-14).
 */
const serviceAuthPath = "/docs/services/authentication";
const serviceAuthPage = () => <ServiceAuthenticationSurface />;

export const ServiceAuthSignedOut = shellStory(
  serviceAuthPath,
  "signed-out",
  serviceAuthPage,
);

export const ServiceAuthSignedIn = shellStory(
  serviceAuthPath,
  "signed-in",
  serviceAuthPage,
);
