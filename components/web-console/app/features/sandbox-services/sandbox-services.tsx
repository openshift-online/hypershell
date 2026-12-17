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
import { type ReactNode, useState } from "react";
import { useIntl } from "react-intl";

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
  const [notice, setNotice] = useState<{ text: string; failed?: boolean }>();
  const current = rows?.find(
    (r) =>
      r.host === selected?.host &&
      r.version === selected.version &&
      r.access === selected.access,
  );
  async function update(row: Service) {
    setBusy(true);
    try {
      const result = await change(row);
      setNotice({
        text: !result.applied
          ? intl.formatMessage(
              {
                id: "sandboxServices.accepted",
                description:
                  "Sandbox services, access change accepted and waiting for the controller",
                defaultMessage:
                  "Access change requested for {host}. It shows as applying until the gateway applies it.",
              },
              { host: row.host },
            )
          : row.access === "public"
            ? intl.formatMessage(
                {
                  id: "sandboxServices.protected",
                  description: "Sandbox services, protected",
                  defaultMessage: "Sign-in required for {host}.",
                },
                { host: row.host },
              )
            : intl.formatMessage(
                {
                  id: "sandboxServices.published",
                  description: "Sandbox services, published",
                  defaultMessage: "Public access enabled for {host}.",
                },
                { host: row.host },
              ),
      });
    } catch (failure) {
      const code =
        typeof failure === "object" &&
        failure !== null &&
        "body" in failure &&
        typeof (failure as { body?: { code?: unknown } }).body?.code ===
          "string"
          ? (failure as { body: { code: string } }).body.code
          : undefined;
      setNotice({
        text:
          code === "stale_version"
            ? intl.formatMessage({
                id: "sandboxServices.staleVersion",
                description:
                  "Sandbox services, the service changed before the access change",
                defaultMessage:
                  "The service changed after you reviewed it. Refresh and review the current service.",
              })
            : code && /^[a-z][a-z0-9_]{0,63}$/.test(code)
              ? intl.formatMessage(
                  {
                    id: "sandboxServices.conflictCode",
                    description:
                      "Sandbox services, access change rejected with an API reason code",
                    defaultMessage:
                      "Access could not be updated (reason: {code}). Refresh and check the current service.",
                  },
                  { code },
                )
              : intl.formatMessage({
                  id: "sandboxServices.conflict",
                  description: "Sandbox services, conflict",
                  defaultMessage:
                    "Access could not be updated. Refresh and check the current service.",
                }),
        failed: true,
      });
    } finally {
      select(undefined);
      setBusy(false);
    }
  }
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
      render: (r) =>
        r.access === "public" ? (
          <Label color="orange">
            {intl.formatMessage({
              id: "sandboxServices.public",
              description: "Sandbox services, public",
              defaultMessage: "Public",
            })}
          </Label>
        ) : (
          <Label color="blue">
            {intl.formatMessage({
              id: "sandboxServices.login",
              description: "Sandbox services, sign-in required access label",
              defaultMessage: "Sign-in required",
            })}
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
            {intl.formatMessage({
              id: "sandboxServices.pending",
              description: "Waiting for a service access change",
              defaultMessage: "Applying change…",
            })}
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
      render: (r) => (
        <Button
          variant="secondary"
          isDisabled={busy || r.applied === false}
          onClick={() => {
            setNotice(undefined);
            if (r.access === "public") void update(r);
            else select(r);
          }}
        >
          {r.access === "public"
            ? intl.formatMessage({
                id: "sandboxServices.require",
                description: "Sandbox services, require sign-in action",
                defaultMessage: "Require sign-in",
              })
            : makePublic}
        </Button>
      ),
    },
  ];
  // Access policy applies only to application-domain addresses, so a gateway
  // with legacy routing shows neither the policy nor its actions.
  const columns = legacy
    ? allColumns.filter((c) => c.id !== "access" && c.id !== "actions")
    : allColumns;
  const makePublic = intl.formatMessage({
    id: "sandboxServices.makePublic",
    description: "Sandbox services, make public",
    defaultMessage: "Make public",
  });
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
              {intl.formatMessage({
                id: "sandboxServices.subtitle",
                description: "Sandbox services, subtitle",
                defaultMessage:
                  "Services exposed through OpenShell require sign-in by default.",
              })}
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
              isInline
              variant={notice.failed ? "danger" : "success"}
              title={notice.text}
            />
          )}
        </div>
      </StackItem>
      {status && <StackItem>{status}</StackItem>}
      {showInventory && warning && <StackItem>{warning}</StackItem>}
      {showInventory && (
        <StackItem>
          <Card>
            <CardBody>
              {error ? (
                <Alert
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
        onClose={() => {
          if (!busy) select(undefined);
        }}
      >
        <ModalHeader
          title={intl.formatMessage({
            id: "sandboxServices.confirm",
            description: "Sandbox services, confirm",
            defaultMessage: "Make service public?",
          })}
          titleIconVariant="warning"
          labelId="publish-title"
        />
        <ModalBody>
          <p>
            <strong>{selected?.name}</strong>
          </p>
          <p style={{ overflowWrap: "anywhere" }}>{selected?.url}</p>
          <p>
            {intl.formatMessage({
              id: "sandboxServices.risk",
              description: "Sandbox services, risk",
              defaultMessage:
                "Anyone who can reach this address can connect without signing in. HyperShell will stop forwarding user identity headers.",
            })}
          </p>
          {(!current || error) && (
            <Alert
              variant="danger"
              isInline
              title={intl.formatMessage({
                id: "sandboxServices.stale",
                description: "Sandbox services, stale",
                defaultMessage: "The service changed. Cancel and refresh.",
              })}
            />
          )}
        </ModalBody>
        <ModalFooter>
          <Button
            variant="danger"
            isLoading={busy}
            isDisabled={!current || busy || !!error}
            onClick={() => {
              if (current) void update(current);
            }}
          >
            {makePublic}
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
