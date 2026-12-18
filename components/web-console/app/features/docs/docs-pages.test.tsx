import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { IntlProvider } from "react-intl";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type MockInstance,
} from "vitest";

import en from "../../../locales/en.json";
import { englishMessages } from "../../i18n/catalog";

const terminalOpen = vi.hoisted(() => vi.fn());
const facts = vi.hoisted(() => ({
  pageViewed: vi.fn(),
  runbookStepRun: vi.fn(),
  signInPromptShown: vi.fn(),
}));
const session = vi.hoisted(() => {
  const value: { data: unknown; isError: boolean; isPending: boolean } = {
    data: undefined,
    isError: false,
    isPending: false,
  };
  return { value };
});

vi.mock("../terminal/terminal-context", () => ({
  useTerminal: () => ({
    close: vi.fn(),
    isOpen: false,
    open: terminalOpen,
    startRunbookEntry: vi.fn(),
    toggle: vi.fn(),
  }),
}));
vi.mock("../../composition/docs-composition", () => ({
  createDocsGatewayNameGenerator: () => () => "calm-river-1a2b",
  docsFacts: facts,
  docsGatewayOperations: {},
}));
vi.mock("../shell/use-session", () => ({
  sessionQueryKey: ["session"],
  useSession: () => session.value,
}));

const { DocsHomePage } = await import("./docs-home-page");
const { InstallHsctlPage, InstallHsctlSurface } =
  await import("./install-hsctl-page");
const { ResourceLimitsPage } = await import("./resource-limits-page");
const { docsMessages } = await import("./docs-messages");
const { ServiceAuthenticationPage, serviceAuthExamples } =
  await import("./service-authentication-page");
const { serviceAuthMessages } =
  await import("./service-authentication-messages");

function LocationProbe() {
  const location = useLocation();
  const href = `${location.pathname}${location.search}`;
  return <output data-testid="location">{href}</output>;
}

/** Asserts the article breadcrumb above the title (WEB-UDOC-04.02). */
function expectDocsBreadcrumb(articleTitle: string) {
  const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
  const items = within(breadcrumb).getAllByRole("listitem");
  expect(items).toHaveLength(2);
  const home = within(breadcrumb).getByRole("link", { name: "Documentation" });
  expect(home.getAttribute("href")).toBe("/docs");
  expect(within(breadcrumb).getAllByRole("link")).toHaveLength(1);
  const current = within(breadcrumb).getByText(articleTitle);
  expect(current.closest("a")).toBeNull();
  expect(current.getAttribute("aria-current")).toBe("page");
  const title = screen.getByRole("heading", { level: 1, name: articleTitle });
  expect(
    breadcrumb.compareDocumentPosition(title) &
      Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  expect(screen.queryByRole("link", { name: "All documentation" })).toBeNull();
}

function renderAt(path: string, element: ReactNode) {
  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route
              element={
                <>
                  {element}
                  <LocationProbe />
                </>
              }
              path="*"
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("docs pages", () => {
  let fetchSpy: MockInstance<typeof fetch>;

  beforeEach(() => {
    fetchSpy = vi.spyOn(globalThis, "fetch");
    session.value = {
      data: { authEnabled: true, authenticated: false, roles: [] },
      isError: false,
      isPending: false,
    };
    facts.pageViewed.mockClear();
    terminalOpen.mockClear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  // Verifies: WEB-UDOC-04, WEB-UDOC-04.01
  it("shows the docs home title, two task cards, and the muted help line", () => {
    renderAt("/docs", <DocsHomePage />);

    expect(
      screen.getByRole("heading", { level: 1, name: "Documentation" }),
    ).toBeTruthy();
    const github = screen.getByRole("link", {
      name: "GitHub and Jira sandbox",
    });
    const gitlab = screen.getByRole("link", {
      name: "GitLab and Jira sandbox",
    });
    expect(github.getAttribute("href")).toBe("/docs/runbooks/github-jira");
    expect(gitlab.getAttribute("href")).toBe("/docs/runbooks/gitlab-jira");
    expect(
      screen.getByText(
        "Set up a sandbox that can reach GitHub and Jira Cloud.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "Set up a sandbox that can reach internal Red Hat GitLab and Jira. Requires Red Hat VPN.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Install hsctl" }).getAttribute("href"),
    ).toBe("/docs/cli/install-hsctl");
    expect(
      screen
        .getByRole("link", { name: "View resource limit help" })
        .getAttribute("href"),
    ).toBe("/docs/refusals/resource-limits");
    expect(
      screen
        .getByRole("link", { name: "Sandbox service authentication" })
        .getAttribute("href"),
    ).toBe("/docs/services/authentication");
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.queryByRole("navigation", { name: "Breadcrumb" })).toBeNull();
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(facts.pageViewed).toHaveBeenCalledWith("/docs", "signed-out");
  });

  // Verifies: WEB-UDOC-04, WEB-UDOC-04.02
  it("shows a breadcrumb to the docs home above the Install hsctl title", async () => {
    const user = userEvent.setup();
    renderAt("/docs/cli/install-hsctl", <InstallHsctlPage />);

    expectDocsBreadcrumb("Install hsctl");

    await user.click(screen.getByRole("link", { name: "Documentation" }));
    expect(screen.getByTestId("location").textContent).toBe("/docs");
  });

  // Verifies: WEB-UDOC-08, WEB-UDOC-08.01
  it("selects the detected macOS tab and records a manual Linux choice", async () => {
    const user = userEvent.setup();
    vi.spyOn(navigator, "platform", "get").mockReturnValue("MacIntel");
    vi.spyOn(navigator, "userAgent", "get").mockReturnValue(
      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)",
    );
    renderAt("/docs/cli/install-hsctl", <InstallHsctlPage />);

    expect(
      screen.getByRole("tab", { name: "macOS" }).getAttribute("aria-selected"),
    ).toBe("true");
    expect(screen.getByText(/hsctl-windows-amd64\.exe/u)).toBeTruthy();

    await user.click(screen.getByRole("tab", { name: "Linux" }));

    expect(screen.getByTestId("location").textContent).toBe(
      "/docs/cli/install-hsctl?os=linux",
    );
    expect(
      screen.getByRole("tab", { name: "Linux" }).getAttribute("aria-selected"),
    ).toBe("true");
    expect(
      screen.getByText(
        (_content, element) =>
          element?.tagName === "CODE" &&
          element.textContent.includes("sha256sum -c -"),
      ),
    ).toBeTruthy();

    await user.click(
      screen.getByRole("button", { name: "Open hsctl terminal" }),
    );
    expect(terminalOpen).toHaveBeenCalled();
  });

  // Verifies: WEB-UDOC-08
  it("lets a valid os parameter override detection", () => {
    vi.spyOn(navigator, "platform", "get").mockReturnValue("MacIntel");
    renderAt("/docs/cli/install-hsctl?os=linux", <InstallHsctlPage />);
    expect(
      screen.getByRole("tab", { name: "Linux" }).getAttribute("aria-selected"),
    ).toBe("true");
  });

  // Verifies: WEB-UDOC-08.03
  it("links to the releases page when no download location is configured", () => {
    renderAt(
      "/docs/cli/install-hsctl",
      <InstallHsctlSurface
        onOpenTerminal={vi.fn()}
        onSelectOs={vi.fn()}
        selectedOs="linux"
      />,
    );
    expect(
      screen
        .getByRole("link", { name: "HyperShell releases page" })
        .getAttribute("href"),
    ).toBe("https://github.com/openshift-online/hypershell/releases");
    expect(
      screen.getByText(
        (_content, element) =>
          element?.tagName === "CODE" &&
          element.textContent.includes("HSCTL_RELEASE"),
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-UDOC-08.02
  it("uses a configured download location", () => {
    renderAt(
      "/docs/cli/install-hsctl",
      <InstallHsctlSurface
        downloadBaseUrl="https://github.com/openshift-online/hypershell/releases/download/release-1"
        onOpenTerminal={vi.fn()}
        onSelectOs={vi.fn()}
        selectedOs="linux"
      />,
    );
    expect(
      screen.queryByRole("link", { name: "HyperShell releases page" }),
    ).toBeNull();
    expect(
      screen.getByText(
        (_content, element) =>
          element?.tagName === "CODE" &&
          element.textContent.includes(
            "HSCTL_URL=https://github.com/openshift-online/hypershell/releases/download/release-1",
          ),
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-UDOC-09, WEB-UDOC-09.01
  it("shows valid refusal context as text and prefills the exception message", async () => {
    const user = userEvent.setup();
    renderAt(
      "/docs/refusals/resource-limits?policy=sandbox-cpu-limit&gateway=team-a",
      <ResourceLimitsPage />,
    );

    const context = screen.getByRole("group", { name: "Refusal details" });
    expect(within(context).getByText("Rule: sandbox-cpu-limit")).toBeTruthy();
    expect(within(context).getByText("Gateway: team-a")).toBeTruthy();
    const message = screen.getByRole<HTMLTextAreaElement>("textbox", {
      name: "Copy exception request message",
    });
    expect(message.value).toContain("Rule: sandbox-cpu-limit");
    expect(message.value).toContain("Gateway: team-a");
    // The copied message keeps one line per field, so the reader can fill in
    // the template (the single-line text input shows it without breaks).
    const copyButton = screen
      .getAllByRole("button", { name: "Copy exception request message" })
      .find((button) => !button.hasAttribute("aria-expanded"));
    if (copyButton === undefined) {
      throw new Error("the exception message copy button is missing");
    }
    const expectedMessage = [
      "Hello platform team, a platform rule refused my sandbox because of its CPU or memory values.",
      "Rule: sandbox-cpu-limit",
      "Gateway: team-a",
      "I need: [CPU and memory values]",
      "Because: [why the defaults aren't enough]",
    ].join("\n");
    await user.click(copyButton);
    expect(await navigator.clipboard.readText()).toBe(expectedMessage);
    // The expanded panel shows the same lines in preformatted text.
    expect(
      document.querySelector(".pf-v6-c-clipboard-copy__expandable-content pre")
        ?.textContent,
    ).toBe(expectedMessage);
    expect(
      screen
        .getByRole("link", { name: "the HyperShell support channel" })
        .getAttribute("href"),
    ).toBe("https://redhat.enterprise.slack.com/archives/C0BR5Q2NNJ0");
    const diagram = screen.getByRole("img", {
      name: "How a sandbox request is checked",
    });
    expect(diagram.querySelector("title")).not.toBeNull();
    expect(diagram.querySelector("desc")).not.toBeNull();
    expect(diagram.textContent).toContain("Refused (over a limit)");
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UDOC-04.02, WEB-UDOC-09
  it("shows the breadcrumb and decorative status icons on the refusal page", () => {
    renderAt("/docs/refusals/resource-limits", <ResourceLimitsPage />);

    expectDocsBreadcrumb("Your sandbox asked for too much CPU or memory");
    for (const [outcome, status] of [
      ["Blocked", "danger"],
      ["Allowed", "success"],
    ] as const) {
      const title = screen.getByText(outcome, { selector: "span" });
      const icon = title.querySelector(".pf-v6-c-icon");
      if (icon === null) {
        throw new Error(`the ${outcome} title has no status icon`);
      }
      expect(title.firstElementChild).toBe(icon);
      expect(title.querySelector(`.pf-m-${status}`)).not.toBeNull();
      expect(icon.querySelector("svg")?.getAttribute("aria-hidden")).toBe(
        "true",
      );
      expect(within(title).queryByRole("img")).toBeNull();
    }
  });

  // Verifies: WEB-UDOC-09.02
  it("ignores an invalid query value everywhere on the page", () => {
    const { container } = renderAt(
      "/docs/refusals/resource-limits?policy=%3Cscript%3Ex%3C%2Fscript%3E",
      <ResourceLimitsPage />,
    );

    expect(container.textContent).not.toContain("<script>");
    expect(screen.queryByRole("group", { name: "Refusal details" })).toBeNull();
    const message = screen.getByRole<HTMLTextAreaElement>("textbox", {
      name: "Copy exception request message",
    });
    expect(message.value).toContain(
      "Rule: [rule name from the refusal message]",
    );
    expect(message.value).not.toContain("script");
  });

  // Verifies: WEB-UDOC-09.03
  it("keeps internal terms out of the refusal page messages", () => {
    const refusalIds = Object.values(docsMessages)
      .map((message) => message.id)
      .filter((id) => id.startsWith("app.docs.refusal."));
    expect(refusalIds.length).toBeGreaterThan(10);
    const catalog = en as Record<string, { defaultMessage: string }>;
    for (const id of refusalIds) {
      const text = catalog[id]?.defaultMessage ?? "";
      expect(text, id).not.toMatch(
        /interceptor|cedar|configmap|grpc|sidecar/iu,
      );
    }
  });

  // Verifies: WEB-UDOC-04.02, WEB-UDOC-14, WEB-UDOC-14.01
  it("renders every section of the service authentication article without an API request", () => {
    const { container, unmount } = renderAt(
      "/docs/services/authentication",
      <ServiceAuthenticationPage />,
    );

    expectDocsBreadcrumb("Sandbox service authentication");
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((heading) => heading.textContent),
    ).toEqual([
      "Overview",
      "Compare the two modes",
      "Headers and cookies in detail",
      "HyperShell SSO: what it does and does not do",
      "Application-managed authentication: two opt-ins",
      "Application-managed authentication: risks",
      "Sessions, CSRF and origin",
      "Changing or revoking access",
      "Examples",
      "Troubleshooting",
    ]);
    const comparison = screen.getByRole("table", {
      name: "Comparison of the two authentication modes",
    });
    expect(
      within(comparison)
        .getAllByRole("columnheader")
        .map((header) => header.textContent),
    ).toEqual([
      "Data or decision",
      "HyperShell SSO (default)",
      "Application-managed authentication",
    ]);
    expect(
      within(comparison)
        .getAllByRole("rowheader")
        .map((header) => header.textContent),
    ).toEqual([
      "Who admits requests",
      "The caller's Authorization header",
      "X-HyperShell-* headers",
      "Proxy credentials, forwarded tokens and forwarded identity headers",
      "Platform cookies and credentials that the HyperShell sign-in creates",
      "Application cookies and Set-Cookie",
    ]);
    const troubleshooting = screen.getByRole("table", {
      name: "Symptoms, causes and fixes",
    });
    expect(within(troubleshooting).getAllByRole("rowheader")).toHaveLength(8);
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(facts.pageViewed).toHaveBeenCalledWith(
      "/docs/services/authentication",
      "signed-out",
    );
    const signedOutText = container.textContent;
    unmount();

    session.value = {
      data: { authEnabled: true, authenticated: true, roles: [] },
      isError: false,
      isPending: false,
    };
    const signedIn = renderAt(
      "/docs/services/authentication",
      <ServiceAuthenticationPage />,
    );
    expect(signedIn.container.textContent).toBe(signedOutText);
    expect(facts.pageViewed).toHaveBeenCalledWith(
      "/docs/services/authentication",
      "signed-in",
    );
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UDOC-14.02
  it("uses the exact header, cookie, path and status names of the ingress contract", () => {
    const { container } = renderAt(
      "/docs/services/authentication",
      <ServiceAuthenticationPage />,
    );
    const text = container.textContent;

    for (const name of [
      "Proxy-Authorization",
      "X-HyperShell-*",
      "X-Auth-Request-*",
      "X-Forwarded-Access-Token",
      "X-Forwarded-User",
      "X-Forwarded-Email",
      "X-Forwarded-Groups",
      "X-Forwarded-Preferred-Username",
      "X-HyperShell-User-ID",
      "X-HyperShell-Name",
      "X-HyperShell-Email",
      "__Host-hs-",
      "_oauth2_proxy",
      "hypershell_",
      "Set-Cookie",
      "Domain",
      "/oauth2/",
      "/oauth2/start",
      "400",
      "401",
      "403",
      "404",
      "421",
      "Bearer",
      "strip",
      "AUTHORIZATION",
      "HyperShell SSO",
      "application-managed authentication",
    ]) {
      expect(text, name).toContain(name);
    }
    expect(text).toContain("joins them with a semicolon and a space (; )");
    expect(text).toContain("/oauth2 and every path under /oauth2/");
    expect(text).toContain(
      "Browser WebSocket APIs cannot set an arbitrary Authorization header.",
    );
  });

  // Verifies: WEB-UDOC-14.02
  it("never calls application-managed authentication public", () => {
    const ids = Object.values(serviceAuthMessages).map((message) => message.id);
    expect(ids.length).toBeGreaterThan(50);
    const catalog = en as Record<string, { defaultMessage: string }>;
    for (const id of ids) {
      const text = catalog[id]?.defaultMessage;
      expect(text, id).toBeDefined();
      expect(text, id).not.toMatch(/\bpublic\b/iu);
    }
  });

  // Verifies: WEB-UDOC-14.03
  it("shows examples with placeholders and no real host or credential", () => {
    const { container } = renderAt(
      "/docs/services/authentication",
      <ServiceAuthenticationPage />,
    );
    const text = container.textContent;

    for (const example of [
      serviceAuthExamples.http,
      serviceAuthExamples.webSocket,
    ]) {
      expect(example).toContain("<service-host>");
      expect(example).toContain("Authorization: Bearer <application-token>");
    }
    expect(serviceAuthExamples.codexAddress).toBe("wss://<service-host>/");
    expect(serviceAuthExamples.codexHeader).toBe(
      "Authorization: Bearer <application-token>",
    );
    expect(serviceAuthExamples.expose).toBe(
      "openshell service expose <sandbox> <port> <service> --authorization-mode bearer-passthrough",
    );
    expect(serviceAuthExamples.list).toBe("openshell service list <sandbox>");
    for (const example of Object.values(serviceAuthExamples)) {
      expect(text).toContain(example);
      expect(example).not.toMatch(/\.(?:com|net|org|io|test)\b|eyJ/u);
    }
    expect(
      screen.getByRole("button", {
        name: "Copy command: HTTP request with an application token",
      }),
    ).toBeTruthy();
  });
});
