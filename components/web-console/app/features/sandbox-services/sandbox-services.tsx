import {
  ResourceRefreshButton,
  ResourceTable,
  type ResourceTableState,
  type ResourceTableColumn,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  Button,
  Card,
  CardBody,
  Content,
  Flex,
  Label,
  Modal,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { ExternalLinkAltIcon } from "@patternfly/react-icons";
import { type ReactNode, useState } from "react";
import { defineMessages, type IntlShape, useIntl } from "react-intl";
import { Link } from "react-router";

import { routePaths } from "../../../shared/routes";
import styles from "./sandbox-services.module.css";

export interface Service {
  host: string;
  url: string;
  gateway: string;
  workspace: string;
  sandbox: string;
  name: string;
  protocol?: string;
  access: "public" | "authenticated";
  version: string;
  applied?: boolean;
  /** Current gateway address while routing is legacy (OSG-SVXT-02). */
  legacy_url?: string;
}
export interface AccessChange {
  applied: boolean;
}
interface Props {
  headingAction?: ReactNode;
  /** Exposure state shown below the heading (WEB-GLIS-33 States). */
  status?: ReactNode;
  /** Whether the inventory table is shown; false while exposure is not enabled. */
  showInventory?: boolean;
  /**
   * Legacy routing (OSG-SVXT-05): rows show their current gateway address and
   * offer no access-policy actions until the cutover completes.
   */
  legacy?: boolean;
  warning?: ReactNode;
  rows?: Service[];
  total?: number;
  state: ResourceTableState;
  onStateChange: (state: ResourceTableState) => void;
  error?: "forbidden" | "unavailable";
  refresh: () => void;
  /** Whether the services query is fetching (the heading refresh spinner). */
  isRefreshing?: boolean;
  /** Whether a Retry refetch is in flight; the error alert stays on screen. */
  isRetrying?: boolean;
  /** Retries a failed load; defaults to refresh. */
  retry?: () => void;
  change: (service: Service) => Promise<AccessChange>;
  copy: (url: string) => Promise<void>;
}
interface Notice {
  text: string;
  /** The reason and recovery step of a failure. */
  detail?: string;
  failed?: boolean;
}

/*
 * OpenShell command-line text in the confirmation dialog. It is not
 * localized; the sandbox placeholder stands in when the name is unknown.
 */
const authorizationFlag = "--authorization-mode";
const argumentSeparator = " ";
const passthroughMode = "bearer-passthrough";
const sandboxPlaceholder = "<sandbox>";
const serviceListCommand = (sandbox?: string) =>
  `openshell service list ${sandbox ?? sandboxPlaceholder}`;

/*
 * The two authentication mode names are a terminology contract shared with
 * the user documentation (WEB-GLIS-33, WEB-UDOC-14).
 */
const modeMessages = defineMessages({
  sso: {
    id: "sandboxServices.mode.sso",
    description:
      "Sandbox services, name of the default authentication mode (HyperShell admits only signed-in callers)",
    defaultMessage: "HyperShell SSO",
  },
  appManaged: {
    id: "sandboxServices.mode.appManaged",
    description:
      "Sandbox services, name of the authentication mode in which the application authenticates every request itself",
    defaultMessage: "Application-managed authentication",
  },
});

/**
 * The authentication mode in effect (OSG-SVCX-16): the desired mode when
 * `applied` is true, the other mode while the change is being applied.
 */
export function modeInEffect(service: Service): Service["access"] {
  if (service.applied !== false) return service.access;
  return service.access === "public" ? "authenticated" : "public";
}

function successText(
  intl: IntlShape,
  toAppManaged: boolean,
  applied: boolean,
  host: string,
): string {
  if (toAppManaged) {
    return applied
      ? intl.formatMessage(
          {
            id: "sandboxServices.appManagedInEffect",
            description:
              "Sandbox services, switch to application-managed authentication applied",
            defaultMessage:
              "Application-managed authentication is in effect for {host}.",
          },
          { host },
        )
      : intl.formatMessage(
          {
            id: "sandboxServices.appManagedApplying",
            description:
              "Sandbox services, switch to application-managed authentication accepted and waiting for the gateway",
            defaultMessage:
              "The switch to application-managed authentication for {host} is being applied. HyperShell SSO stays in effect until the gateway applies it.",
          },
          { host },
        );
  }
  return applied
    ? intl.formatMessage(
        {
          id: "sandboxServices.ssoInEffect",
          description: "Sandbox services, HyperShell SSO restored and applied",
          defaultMessage: "HyperShell SSO is in effect for {host}.",
        },
        { host },
      )
    : intl.formatMessage(
        {
          id: "sandboxServices.ssoApplying",
          description:
            "Sandbox services, restore of HyperShell SSO accepted and waiting for the gateway",
          defaultMessage:
            "The switch to HyperShell SSO for {host} is being applied. Application-managed authentication stays in effect until the gateway applies it.",
        },
        { host },
      );
}

function failureDetails(failure: unknown): {
  statusCode?: number;
  code?: string;
} {
  if (typeof failure !== "object" || failure === null) return {};
  const record = failure as {
    statusCode?: unknown;
    code?: unknown;
    body?: { code?: unknown };
  };
  const statusCode =
    typeof record.statusCode === "number" ? record.statusCode : undefined;
  const raw =
    typeof record.body?.code === "string"
      ? record.body.code
      : typeof record.code === "string"
        ? record.code
        : undefined;
  // Only a code from the API's bounded vocabulary format is shown.
  const code = raw && /^[a-z][a-z0-9_]{0,63}$/.test(raw) ? raw : undefined;
  return { statusCode, code };
}

/** The reason and the recovery step of a failed access change. */
function failureText(intl: IntlShape, failure: unknown): string {
  const { statusCode, code } = failureDetails(failure);
  if (code === "stale_version")
    return intl.formatMessage({
      id: "sandboxServices.staleVersion",
      description:
        "Sandbox services, the service changed before the access change",
      defaultMessage:
        "The service changed after you reviewed it. Refresh and review the current service.",
    });
  if (code === "service_not_found" || statusCode === 404)
    return intl.formatMessage({
      id: "sandboxServices.notFound",
      description:
        "Sandbox services, the service is no longer in the inventory",
      defaultMessage:
        "The service is no longer in the current inventory. Refresh the inventory.",
    });
  if (statusCode === 401 || statusCode === 403)
    return intl.formatMessage({
      id: "sandboxServices.denied",
      description:
        "Sandbox services, the caller may not change the authentication mode",
      defaultMessage:
        "You do not have permission to change the authentication mode of this service. Ask a gateway owner or administrator.",
    });
  if (code === "inventory_unavailable" && statusCode === 409)
    return intl.formatMessage({
      id: "sandboxServices.inventoryOffline",
      description:
        "Sandbox services, exposure is off or the controller is disconnected",
      defaultMessage:
        "Service exposure is not enabled or the cluster controller is disconnected. Try again when the gateway reports its services.",
    });
  if (
    code === "inventory_unavailable" ||
    (statusCode !== undefined && statusCode >= 500)
  )
    return intl.formatMessage({
      id: "sandboxServices.unavailable",
      description: "Sandbox services, the service inventory is unavailable",
      defaultMessage:
        "The service inventory could not be updated. Try again later.",
    });
  if (code)
    return intl.formatMessage(
      {
        id: "sandboxServices.conflictCode",
        description:
          "Sandbox services, access change rejected with an API reason code",
        defaultMessage:
          "The authentication mode could not be changed (reason: {code}). Refresh and check the current service.",
      },
      { code },
    );
  return intl.formatMessage({
    id: "sandboxServices.conflict",
    description: "Sandbox services, access change failed without a reason",
    defaultMessage:
      "The authentication mode could not be changed. Refresh and check the current service.",
  });
}

export function SandboxServices({
  headingAction,
  status,
  showInventory = true,
  legacy = false,
  warning,
  rows,
  total,
  state,
  onStateChange,
  error,
  refresh,
  isRefreshing = false,
  isRetrying = false,
  retry = refresh,
  change,
  copy,
}: Props) {
  const intl = useIntl();
  const address = (service: Service) =>
    legacy ? service.legacy_url : service.url;
  const [selected, select] = useState<Service>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<Notice>();
  // A failed switch keeps the dialog open with the reason and the recovery
  // (WEB-GLIS-33.01).
  const [dialogFailure, setDialogFailure] = useState<string>();
  // The row whose restore of HyperShell SSO is in flight.
  const [restoring, setRestoring] = useState<string>();
  const current = rows?.find(
    (r) =>
      r.host === selected?.host &&
      r.version === selected.version &&
      r.access === selected.access,
  );
  const modeName = (access: Service["access"]) =>
    access === "public"
      ? intl.formatMessage(modeMessages.appManaged)
      : intl.formatMessage(modeMessages.sso);
  /**
   * Sends the other access policy than the reviewed desired one: a switch to
   * application-managed authentication from the dialog, or a restore of
   * HyperShell SSO from the row (WEB-GLIS-33.01, WEB-GLIS-33.09).
   */
  async function update(row: Service) {
    const toAppManaged = row.access === "authenticated";
    setBusy(true);
    setDialogFailure(undefined);
    try {
      const result = await change(row);
      setNotice({
        text: successText(intl, toAppManaged, result.applied, row.host),
      });
      select(undefined);
    } catch (failure) {
      const reason = failureText(intl, failure);
      if (toAppManaged) {
        setDialogFailure(reason);
      } else {
        setNotice({
          text: intl.formatMessage(
            {
              id: "sandboxServices.restoreFailed",
              description:
                "Sandbox services, restoring HyperShell SSO failed; reason follows",
              defaultMessage: "Could not restore HyperShell SSO for {host}.",
            },
            { host: row.host },
          ),
          detail: reason,
          failed: true,
        });
      }
    } finally {
      setBusy(false);
    }
  }
  const switchToAppManaged = intl.formatMessage({
    id: "sandboxServices.switchAppManaged",
    description:
      "Sandbox services, action that switches a service to application-managed authentication",
    defaultMessage: "Switch to application-managed authentication",
  });
  const restoreSso = intl.formatMessage({
    id: "sandboxServices.restoreSso",
    description:
      "Sandbox services, action that restores HyperShell SSO for a service",
    defaultMessage: "Restore HyperShell SSO",
  });
  const articleName = intl.formatMessage({
    id: "sandboxServices.articleLink",
    description:
      "Sandbox services, link text naming the service authentication article",
    defaultMessage: "Sandbox service authentication",
  });
  const actions = intl.formatMessage({
    id: "sandboxServices.actions",
    description: "Sandbox services, actions",
    defaultMessage: "Actions",
  });
  const allColumns: ResourceTableColumn<Service>[] = [
    {
      id: "name",
      width: 15,
      label: intl.formatMessage({
        id: "sandboxServices.service",
        description: "Sandbox services, service",
        defaultMessage: "Service",
      }),
      render: (r) => (
        <>
          <strong>{r.name}</strong>
          <div>
            {r.protocol
              ? r.protocol.toUpperCase()
              : intl.formatMessage({
                  id: "sandboxServices.web",
                  description: "Sandbox services, web",
                  defaultMessage: "HTTPS",
                })}
          </div>
        </>
      ),
    },
    {
      id: "workspace",
      sortable: false,
      label: intl.formatMessage({
        id: "sandboxServices.workspace",
        description: "Sandbox services, workspace",
        defaultMessage: "Sandbox",
      }),
      render: (r) => <>{[r.workspace, r.sandbox].join(" / ")}</>,
    },
    {
      id: "access",
      label: intl.formatMessage({
        id: "sandboxServices.access",
        description: "Sandbox services, access",
        defaultMessage: "Access",
      }),
      // The mode in effect: the desired mode once applied, the other mode
      // while the change is applied (OSG-SVCX-16, WEB-GLIS-33.10).
      render: (r) => (
        <Label color={modeInEffect(r) === "public" ? "orange" : "blue"}>
          <span className="pf-v6-u-text-wrap pf-v6-u-text-break-word">
            {modeName(modeInEffect(r))}
          </span>
        </Label>
      ),
    },
    {
      id: "endpoint",
      width: 25,
      label: legacy
        ? intl.formatMessage({
            id: "sandboxServices.legacyEndpoint",
            description:
              "Sandbox services, column with the gateway address a service uses before the cutover",
            defaultMessage: "Current gateway address",
          })
        : intl.formatMessage({
            id: "sandboxServices.endpoint",
            description: "Sandbox services, endpoint",
            defaultMessage: "Endpoint",
          }),
      render: (r) => {
        const url = address(r);
        if (!url)
          return intl.formatMessage({
            id: "sandboxServices.legacyEndpointUnknown",
            description:
              "Sandbox services, the controller has not reported the current gateway address",
            defaultMessage: "Unknown",
          });
        return (
          <div style={{ overflowWrap: "anywhere", maxWidth: "24rem" }}>
            <a href={url} target="_blank" rel="noopener noreferrer">
              {url}
            </a>
            <div>
              <Button
                variant="link"
                isInline
                onClick={() => {
                  void copy(url).then(
                    () => {
                      setNotice({
                        text: intl.formatMessage({
                          id: "sandboxServices.copied",
                          description: "Sandbox services, copied",
                          defaultMessage: "Address copied.",
                        }),
                      });
                    },
                    () => {
                      setNotice({
                        text: intl.formatMessage({
                          id: "sandboxServices.copyFailed",
                          description: "Sandbox services, copy failed",
                          defaultMessage:
                            "Select the address and copy it manually.",
                        }),
                        failed: true,
                      });
                    },
                  );
                }}
              >
                {intl.formatMessage({
                  id: "sandboxServices.copy",
                  description: "Sandbox services, copy",
                  defaultMessage: "Copy address",
                })}
              </Button>
            </div>
          </div>
        );
      },
    },
    {
      id: "status",
      sortable: false,
      label: intl.formatMessage({
        id: "sandboxServices.status",
        description: "Sandbox services, status column",
        defaultMessage: "Status",
      }),
      render: (r) =>
        legacy ? (
          intl.formatMessage({
            id: "sandboxServices.legacyRouting",
            description:
              "Sandbox services, status of a service served through its current gateway address before the cutover",
            defaultMessage: "Legacy routing",
          })
        ) : r.applied === false ? (
          <Label>
            <span className="pf-v6-u-text-wrap pf-v6-u-text-break-word">
              {intl.formatMessage(
                {
                  id: "sandboxServices.pending",
                  description:
                    "Sandbox services, status while a change of authentication mode is applied; mode is the desired mode name",
                  defaultMessage: "Switch to {mode} is being applied",
                },
                {
                  mode:
                    r.access === "public"
                      ? intl.formatMessage({
                          id: "sandboxServices.pendingAppManaged",
                          description:
                            "Sandbox services, desired mode name inside the applying status, lowercase within a sentence",
                          defaultMessage: "application-managed authentication",
                        })
                      : modeName("authenticated"),
                },
              )}
            </span>
          </Label>
        ) : (
          intl.formatMessage({
            id: "sandboxServices.active",
            description: "Sandbox services, access applied status",
            defaultMessage: "Active",
          })
        ),
    },
    {
      id: "actions",
      label: actions,
      sortable: false,
      // The action follows the desired mode, so a pending switch can be
      // reversed (WEB-GLIS-33).
      render: (r) => (
        <Button
          variant="secondary"
          className="pf-v6-u-text-wrap pf-v6-u-text-break-word"
          isDisabled={busy}
          isLoading={busy && restoring === r.host}
          onClick={() => {
            setNotice(undefined);
            setDialogFailure(undefined);
            if (r.access === "public") {
              setRestoring(r.host);
              void update(r).finally(() => {
                setRestoring(undefined);
              });
            } else select(r);
          }}
        >
          {r.access === "public" ? restoreSso : switchToAppManaged}
        </Button>
      ),
    },
  ];
  // Access policy applies only to application-domain addresses, so a gateway
  // with legacy routing shows neither the policy nor its actions.
  const columns = legacy
    ? allColumns.filter((c) => c.id !== "access" && c.id !== "actions")
    : allColumns;
  const title = intl.formatMessage({
    id: "sandboxServices.title",
    description: "Sandbox services, title",
    defaultMessage: "Sandbox services",
  });
  // The table toolbar holds the refresh action (WEB-GLIS-33). While the
  // inventory loads or failed to load, the table is not shown, so the heading
  // block holds a plain refresh button instead (WEB-GLIS-07).
  const tableShown = !error && rows !== undefined;
  const headingRefresh =
    showInventory && !tableShown ? (
      <ResourceRefreshButton
        ariaLabel={intl.formatMessage({
          id: "sandboxServices.refreshServices",
          description: "Sandbox services, heading refresh button label",
          defaultMessage: "Refresh services",
        })}
        isRefreshing={isRefreshing}
        onRefresh={refresh}
      />
    ) : undefined;
  return (
    <Stack hasGutter style={{ height: "auto" }}>
      <StackItem>
        <Flex
          justifyContent={{ default: "justifyContentSpaceBetween" }}
          flexWrap={{ default: "wrap" }}
          alignItems={{ default: "alignItemsCenter" }}
        >
          <div>
            <Title headingLevel="h2" size="xl">
              {title}
            </Title>
            <Content component="p">
              {intl.formatMessage(
                {
                  id: "sandboxServices.subtitle",
                  description:
                    "Sandbox services, heading description; link is the service authentication article link",
                  defaultMessage:
                    "Services exposed through OpenShell use HyperShell SSO by default. To compare the authentication modes, read {link}.",
                },
                {
                  link: (
                    <Link to={routePaths.docsServicesAuthentication}>
                      {articleName}
                    </Link>
                  ),
                },
              )}
            </Content>
          </div>
          {headingRefresh || headingAction ? (
            <Flex
              alignItems={{ default: "alignItemsCenter" }}
              spaceItems={{ default: "spaceItemsSm" }}
            >
              {headingAction}
              {headingRefresh}
            </Flex>
          ) : null}
        </Flex>
      </StackItem>
      <StackItem>
        <div role="status" aria-live="polite">
          {notice && (
            <Alert
              component="h3"
              isInline
              variant={notice.failed ? "danger" : "success"}
              title={notice.text}
            >
              {notice.detail}
            </Alert>
          )}
        </div>
      </StackItem>
      {status && <StackItem>{status}</StackItem>}
      {showInventory && warning && <StackItem>{warning}</StackItem>}
      {showInventory && (
        <StackItem>
          <Card>
            <CardBody className={styles.inventory}>
              {error ? (
                <Alert
                  component="h3"
                  isInline
                  variant="danger"
                  title={
                    error === "forbidden"
                      ? intl.formatMessage({
                          id: "sandboxServices.forbidden",
                          description: "Sandbox services, forbidden",
                          defaultMessage:
                            "You do not have permission to manage services.",
                        })
                      : intl.formatMessage({
                          id: "sandboxServices.error",
                          description: "Sandbox services, error",
                          defaultMessage: "Service inventory unavailable.",
                        })
                  }
                >
                  <Button
                    variant="link"
                    isInline
                    isDisabled={isRetrying}
                    isLoading={isRetrying}
                    spinnerAriaValueText={intl.formatMessage({
                      id: "sandboxServices.retrying",
                      description: "Sandbox services, retry in progress",
                      defaultMessage: "Retrying",
                    })}
                    onClick={retry}
                  >
                    {intl.formatMessage({
                      id: "sandboxServices.retry",
                      description: "Sandbox services, retry",
                      defaultMessage: "Retry",
                    })}
                  </Button>
                </Alert>
              ) : !rows ? (
                <Spinner
                  aria-label={intl.formatMessage({
                    id: "sandboxServices.loading",
                    description: "Sandbox services, loading",
                    defaultMessage: "Loading services",
                  })}
                />
              ) : (
                <ResourceTable
                  id="sandbox-services"
                  ariaLabel={title}
                  columns={columns}
                  getRowKey={(r) => r.host}
                  itemCount={total ?? 0}
                  rows={rows}
                  state={state}
                  pageSizeOptions={[20, 50, 100]}
                  searchMaxLength={256}
                  onStateChange={onStateChange}
                  onClearFilters={() => {
                    onStateChange({ ...state, query: "", page: 1 });
                  }}
                  labels={{
                    actions: actions,
                    clearFilters: intl.formatMessage({
                      id: "sandboxServices.clear",
                      description: "Sandbox services, clear",
                      defaultMessage: "Clear filters",
                    }),
                    emptyBody: intl.formatMessage({
                      id: "sandboxServices.emptyBody",
                      description: "Sandbox services, empty body",
                      defaultMessage:
                        "Expose a service using the OpenShell CLI.",
                    }),
                    emptyTitle: intl.formatMessage({
                      id: "sandboxServices.empty",
                      description: "Sandbox services, empty",
                      defaultMessage: "No exposed services",
                    }),
                    noResultsBody: intl.formatMessage({
                      id: "sandboxServices.noResultsBody",
                      description: "Sandbox services, no results body",
                      defaultMessage: "Try another search.",
                    }),
                    noResultsTitle: intl.formatMessage({
                      id: "sandboxServices.noResults",
                      description: "Sandbox services, no results",
                      defaultMessage: "No matching services",
                    }),
                    resultsCountContext: intl.formatMessage({
                      id: "sandboxServices.count",
                      description: "Sandbox services, count",
                      defaultMessage: "services",
                    }),
                    searchAriaLabel: intl.formatMessage({
                      id: "sandboxServices.search",
                      description: "Sandbox services, search",
                      defaultMessage: "Search services",
                    }),
                    searchPlaceholder: intl.formatMessage({
                      id: "sandboxServices.placeholder",
                      description: "Sandbox services, placeholder",
                      defaultMessage: "Search services",
                    }),
                  }}
                  primaryAction={
                    <Button variant="secondary" onClick={refresh}>
                      {intl.formatMessage({
                        id: "sandboxServices.refresh",
                        description: "Sandbox services, refresh",
                        defaultMessage: "Refresh",
                      })}
                    </Button>
                  }
                />
              )}
            </CardBody>
          </Card>
        </StackItem>
      )}
      <Modal
        isOpen={!!selected}
        variant="small"
        aria-labelledby="publish-title"
        aria-describedby="publish-warning"
        onClose={() => {
          if (!busy) select(undefined);
        }}
      >
        <ModalHeader
          title={
            <span className="pf-v6-u-text-wrap pf-v6-u-text-break-word">
              {intl.formatMessage({
                id: "sandboxServices.confirm",
                description:
                  "Sandbox services, title of the confirmation for application-managed authentication",
                defaultMessage: "Switch to application-managed authentication?",
              })}
            </span>
          }
          titleIconVariant="warning"
          labelId="publish-title"
        />
        <ModalBody>
          <Stack hasGutter>
            <div>
              <p>
                <strong>{selected?.name}</strong>
              </p>
              <p style={{ overflowWrap: "anywhere" }}>{selected?.url}</p>
            </div>
            <p id="publish-warning">
              <strong>
                {intl.formatMessage({
                  id: "sandboxServices.risk",
                  description:
                    "Sandbox services, warning before switching to application-managed authentication",
                  defaultMessage:
                    "Anyone on the internet can reach this service. The application can receive caller Bearer tokens if OpenShell bearer passthrough is enabled. If the application does not check credentials, anyone can use it. Confirm that the application protects its data and actions before continuing.",
                })}
              </strong>
            </p>
            <p>
              {intl.formatMessage(
                {
                  id: "sandboxServices.passthrough",
                  description:
                    "Sandbox services, bearer passthrough is a separate OpenShell opt-in; flag and command are code",
                  defaultMessage:
                    "Bearer passthrough is a separate opt-in in the OpenShell declaration of the service ({flag}) and is off by default. HyperShell cannot verify it. {command} shows it in the AUTHORIZATION column.",
                },
                {
                  flag: (
                    <code className={styles.flag}>
                      <span>{authorizationFlag}</span>
                      {argumentSeparator}
                      <span>{passthroughMode}</span>
                    </code>
                  ),
                  command: (
                    <code style={{ overflowWrap: "anywhere" }}>
                      {serviceListCommand(selected?.sandbox)}
                    </code>
                  ),
                },
              )}
            </p>
            <p>
              {intl.formatMessage({
                id: "sandboxServices.identity",
                description:
                  "Sandbox services, effects of application-managed authentication on identity and tokens",
                defaultMessage:
                  "The application stops receiving HyperShell identity headers. Clients must never send HyperShell, Red Hat SSO or gateway tokens to this service. You can restore HyperShell SSO at any time from the service row.",
              })}
            </p>
            <div>
              <Button
                aria-label={intl.formatMessage(
                  {
                    id: "sandboxServices.articleLinkNewTab",
                    description:
                      "Sandbox services, accessible name of the article link that opens in a new tab",
                    defaultMessage: "{label} (opens in a new tab)",
                  },
                  { label: articleName },
                )}
                component="a"
                href={routePaths.docsServicesAuthentication}
                icon={<ExternalLinkAltIcon />}
                iconPosition="end"
                isInline
                rel="noopener noreferrer"
                target="_blank"
                variant="link"
              >
                {articleName}
              </Button>
            </div>
            {/* The reason of a failed switch is announced in the dialog. */}
            <div aria-live="polite">
              {dialogFailure && (
                <Alert
                  component="h2"
                  variant="danger"
                  isInline
                  title={intl.formatMessage(
                    {
                      id: "sandboxServices.switchFailed",
                      description:
                        "Sandbox services, switching to application-managed authentication failed; reason follows",
                      defaultMessage:
                        "Could not switch {host} to application-managed authentication.",
                    },
                    { host: selected?.host ?? "" },
                  )}
                >
                  {dialogFailure}
                </Alert>
              )}
            </div>
            {!dialogFailure && (!current || error) && (
              <Alert
                component="h2"
                variant="danger"
                isInline
                title={intl.formatMessage({
                  id: "sandboxServices.stale",
                  description: "Sandbox services, stale",
                  defaultMessage: "The service changed. Cancel and refresh.",
                })}
              />
            )}
          </Stack>
        </ModalBody>
        <ModalFooter className="pf-v6-u-flex-wrap">
          <Button
            variant="danger"
            className="pf-v6-u-text-wrap pf-v6-u-text-break-word"
            isLoading={busy}
            isDisabled={!current || !!error}
            isAriaDisabled={busy}
            onClick={() => {
              if (current && !busy) void update(current);
            }}
          >
            {switchToAppManaged}
          </Button>
          <Button
            variant="link"
            isDisabled={busy}
            onClick={() => {
              select(undefined);
            }}
          >
            {intl.formatMessage({
              id: "sandboxServices.cancel",
              description: "Sandbox services, cancel",
              defaultMessage: "Cancel",
            })}
          </Button>
        </ModalFooter>
      </Modal>
    </Stack>
  );
}
