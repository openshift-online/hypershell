import { describe, expect, it } from "vitest";

import {
  buildCiTrustCreateInput,
  ciForgeHasField,
  ciTrustNeedsPolling,
  ciTrustRefusal,
  ciTrustRegistrationState,
  ciTrustStatus,
  clearHiddenCiTrustFields,
  emptyCiTrustFormValues,
  validateCiEvents,
  validateCiTrustForm,
} from "./ci-trust-rules";
import { GatewayOperationError } from "./gateway-types";

const options = {
  allowedRoles: ["openshell-user", "openshell-admin"],
  brokerAvailable: true,
  canManage: true,
  gatewayId: "gw-1",
  providers: [
    {
      forge: "github" as const,
      id: "prov-gh",
      name: "github-actions",
      ready: true,
    },
    {
      forge: "gitlab" as const,
      id: "prov-gl",
      name: "gitlab-ci",
      ready: false,
    },
  ],
  providersTotal: 2,
};

const readyStatus = {
  exchangeEndpoint: "https://broker.example/exchange",
  workspace: "ci",
};

describe("CI trust rules", () => {
  // Verifies: WEB-CIT-08
  it("shows only the subject fields of the selected forge", () => {
    expect(ciForgeHasField("github", "events")).toBe(true);
    expect(ciForgeHasField("github", "environment")).toBe(true);
    expect(ciForgeHasField("github", "project_path")).toBe(false);
    expect(ciForgeHasField("gitlab", "project_path")).toBe(true);
    expect(ciForgeHasField("gitlab", "events")).toBe(false);
    expect(ciForgeHasField("gitlab", "workflow_ref")).toBe(false);
    expect(ciForgeHasField("forgejo", "ref")).toBe(true);
    expect(ciForgeHasField("forgejo", "environment")).toBe(false);
    expect(ciForgeHasField(undefined, "repository")).toBe(false);
  });

  // Verifies: WEB-CIT-09
  it.each([
    [[], { kind: "empty" }],
    [["push", "pull_request_target"], { kind: "pull-request-target" }],
    [["Push"], { kind: "invalid-name", name: "Push" }],
    [["1push"], { kind: "invalid-name", name: "1push" }],
    [
      [`a${"b".repeat(64)}`],
      { kind: "invalid-name", name: `a${"b".repeat(64)}` },
    ],
    [["push", "push"], { kind: "duplicate", name: "push" }],
    [
      Array.from({ length: 21 }, (_value, index) => `event_${String(index)}`),
      { kind: "too-many" },
    ],
  ] as const)("refuses the event list %j before a request", (events, error) => {
    expect(validateCiEvents(events)).toEqual(error);
  });

  // Verifies: WEB-CIT-09
  it("accepts 1 to 20 well-formed event names", () => {
    expect(
      validateCiEvents(["push", "release", "workflow_run"]),
    ).toBeUndefined();
    expect(
      validateCiEvents(
        Array.from({ length: 20 }, (_value, index) => `event_${String(index)}`),
      ),
    ).toBeUndefined();
  });

  // Verifies: WEB-CIT-08, WEB-CIT-09
  it("checks the required fields of the selected forge in form order", () => {
    const empty = emptyCiTrustFormValues(options);
    expect(empty.role).toBe("openshell-user");
    expect(validateCiTrustForm(empty, undefined)).toEqual([
      { field: "providerId" },
    ]);
    expect(
      validateCiTrustForm({ ...empty, providerId: "prov-unknown" }, undefined),
    ).toEqual([{ field: "providerId" }]);
    expect(
      validateCiTrustForm(
        { ...empty, eventsMode: "choose", providerId: "prov-gh" },
        "github",
      ),
    ).toEqual([
      { field: "repository" },
      { error: { kind: "empty" }, field: "events" },
    ]);
    expect(
      validateCiTrustForm({ ...empty, providerId: "prov-gl" }, "gitlab"),
    ).toEqual([{ field: "projectPath" }]);
    expect(
      validateCiTrustForm(
        { ...empty, providerId: "prov-gh", repository: "acme/app", role: "" },
        "github",
      ),
    ).toEqual([{ field: "role" }]);
    expect(
      emptyCiTrustFormValues({ allowedRoles: ["openshell-admin"] }).role,
    ).toBe("openshell-admin");
  });

  // Verifies: WEB-CIT-08.02
  it("clears the values of fields that the new forge hides", () => {
    const values = {
      ...emptyCiTrustFormValues(options),
      environment: "production",
      events: ["push"],
      eventsMode: "choose" as const,
      projectPath: "group/app",
      refProtected: true,
      repository: "acme/app",
      workflowRef: "acme/app/.github/workflows/ci.yml@refs/heads/main",
    };
    expect(clearHiddenCiTrustFields(values, "forgejo")).toMatchObject({
      environment: "",
      events: [],
      eventsMode: "default",
      projectPath: "",
      refProtected: false,
      repository: "acme/app",
      workflowRef: "",
    });
    expect(clearHiddenCiTrustFields(values, "github")).toMatchObject({
      events: ["push"],
      projectPath: "",
    });
  });

  // Verifies: WEB-CIT-08, WEB-CIT-09
  it("sends only set, trimmed keys of the forge, events only when chosen, and no empty name", () => {
    const values = {
      ...emptyCiTrustFormValues(options),
      environment: " production ",
      events: ["push", "release"],
      eventsMode: "choose" as const,
      providerId: "prov-gh",
      repository: " acme/app ",
    };
    expect(buildCiTrustCreateInput(values, "github", "gw-1")).toEqual({
      ciProviderId: "prov-gh",
      gatewayId: "gw-1",
      role: "openshell-user",
      subject: {
        environment: "production",
        events: ["push", "release"],
        repository: "acme/app",
      },
    });
    expect(
      buildCiTrustCreateInput(
        {
          ...values,
          eventsMode: "default",
          name: " acme-ci ",
          ref: "refs/heads/main",
          refProtected: true,
          workflowRef: "wf",
        },
        "github",
        "gw-1",
      ),
    ).toEqual({
      ciProviderId: "prov-gh",
      gatewayId: "gw-1",
      name: "acme-ci",
      role: "openshell-user",
      subject: {
        environment: "production",
        ref: "refs/heads/main",
        ref_protected: true,
        repository: "acme/app",
        workflow_ref: "wf",
      },
    });
    expect(
      buildCiTrustCreateInput(
        { ...values, projectPath: "group/app", providerId: "prov-gl" },
        "gitlab",
        "gw-1",
      ).subject,
    ).toEqual({ environment: "production", project_path: "group/app" });
  });

  // Verifies: WEB-CIT-04, WEB-CIT-04.01, WEB-CIT-11
  it("maps every row of the status table", () => {
    expect(
      ciTrustStatus({ ciProviderId: "prov-gh", status: {} }, options),
    ).toBe("setting-up");
    expect(
      ciTrustStatus(
        { ciProviderId: "prov-gh", status: { workspace: "ci" } },
        options,
      ),
    ).toBe("setting-up");
    expect(
      ciTrustStatus({ ciProviderId: "prov-gh", status: readyStatus }, options),
    ).toBe("ready");
    expect(
      ciTrustStatus({ ciProviderId: "prov-gl", status: readyStatus }, options),
    ).toBe("provider-not-ready");
    expect(
      ciTrustStatus({ ciProviderId: "prov-9", status: readyStatus }, options),
    ).toBe("unknown");
    expect(
      ciTrustStatus(
        { ciProviderId: "prov-gh", status: readyStatus },
        undefined,
      ),
    ).toBe("unknown");
    expect(ciTrustNeedsPolling({ status: {} })).toBe(true);
    expect(ciTrustNeedsPolling({ status: readyStatus })).toBe(false);
  });

  // Verifies: WEB-CIT-05
  it("maps the repository registration", () => {
    expect(ciTrustRegistrationState(undefined)).toEqual({ kind: "verified" });
    expect(ciTrustRegistrationState("verified")).toEqual({ kind: "verified" });
    expect(ciTrustRegistrationState("repository_not_verified")).toEqual({
      kind: "repository-not-verified",
    });
    expect(ciTrustRegistrationState("repository_not_registered")).toEqual({
      kind: "repository-not-registered",
    });
    expect(ciTrustRegistrationState("pending_review")).toEqual({
      kind: "unknown",
      value: "pending_review",
    });
  });

  // Verifies: WEB-CIT-08, WEB-CIT-10
  it("maps API refusals by reason code", () => {
    const invalid = (detail: string) =>
      new GatewayOperationError("invalid", { detail });
    expect(
      ciTrustRefusal(
        invalid("event_not_allowed: subject.events: pull_request_target"),
      ),
    ).toEqual({ kind: "event-not-allowed" });
    expect(
      ciTrustRefusal(
        invalid(
          "field_not_supported_by_provider: subject.events: not defined for gitlab",
        ),
      ),
    ).toEqual({ key: "events", kind: "field-not-supported" });
    expect(
      ciTrustRefusal(invalid("field_not_supported_by_provider: events")),
    ).toEqual({ key: "events", kind: "field-not-supported" });
    expect(
      ciTrustRefusal(
        invalid("repository_not_registered: acme/app has no registration"),
      ),
    ).toEqual({ kind: "repository-not-registered" });
    expect(ciTrustRefusal(invalid("role is required"))).toEqual({
      kind: "invalid",
      reason: "role is required",
    });
    expect(ciTrustRefusal(new GatewayOperationError("invalid"))).toEqual({
      kind: "invalid",
      reason: "",
    });
    expect(ciTrustRefusal(new GatewayOperationError("denied"))).toEqual({
      kind: "denied",
    });
    expect(ciTrustRefusal(new GatewayOperationError("conflict"))).toEqual({
      kind: "conflict",
    });
    expect(ciTrustRefusal(new GatewayOperationError("not-found"))).toEqual({
      kind: "not-found",
    });
    expect(ciTrustRefusal(new GatewayOperationError("unavailable"))).toEqual({
      kind: "failed",
    });
    expect(ciTrustRefusal(new Error("boom"))).toEqual({ kind: "failed" });
  });
});
