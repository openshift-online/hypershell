import {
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
  access: "public" | "authenticated";
  version: string;
  applied?: boolean;
}
interface Props {
  headingAction?: ReactNode;
  rows?: Service[];
  error?: "forbidden" | "unavailable";
  refresh: () => void;
  change: (service: Service) => Promise<void>;
  copy: (url: string) => Promise<void>;
}
const address = (service: Service) => service.url;
export function SandboxServices({
  headingAction,
  rows,
  error,
  refresh,
  change,
  copy,
}: Props) {
  const intl = useIntl();
  const [state, setState] = useState<ResourceTableState>({
    query: "",
    page: 1,
    pageSize: 10,
    sortColumnId: "name",
    sortDirection: "asc",
  });
  const [selected, select] = useState<Service>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ text: string; failed?: boolean }>();
  const matches = (rows ?? []).filter((r) =>
    [r.gateway, r.workspace, r.sandbox, r.name, r.host, r.access].some((v) =>
      v.toLowerCase().includes(state.query.trim().toLowerCase()),
    ),
  );
  function sortKey(row: Service) {
    switch (state.sortColumnId) {
      case "workspace":
        return [row.workspace, row.sandbox].join("/");
      case "endpoint":
        return row.host;
      case "name":
        return row.name;
      case "access":
        return row.access;
      default:
        return row.gateway;
    }
  }
  matches.sort(
    (a, b) =>
      sortKey(a).localeCompare(sortKey(b)) *
      (state.sortDirection === "asc" ? 1 : -1),
  );
  const page = Math.min(
    state.page,
    Math.max(1, Math.ceil(matches.length / state.pageSize)),
  );
  const current = rows?.find(
    (r) =>
      r.host === selected?.host &&
      r.version === selected.version &&
      r.access === selected.access,
  );
  async function update(row: Service) {
    setBusy(true);
    try {
      await change(row);
      setNotice({
        text:
          row.access === "public"
            ? intl.formatMessage(
                {
                  id: "sandboxServices.protected",
                  description: "Sandbox services, protected",
                  defaultMessage: "Login required for {host}.",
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
    } catch {
      setNotice({
        text: intl.formatMessage({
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
  const columns: ResourceTableColumn<Service>[] = [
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
            {intl.formatMessage({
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
        r.applied === false ? (
          <Label>
            {intl.formatMessage({
              id: "sandboxServices.pending",
              description: "Waiting for a service access change",
              defaultMessage: "Applying change…",
            })}
          </Label>
        ) : r.access === "public" ? (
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
              description: "Sandbox services, login",
              defaultMessage: "Login required",
            })}
          </Label>
        ),
    },
    {
      id: "endpoint",
      width: 25,
      label: intl.formatMessage({
        id: "sandboxServices.endpoint",
        description: "Sandbox services, endpoint",
        defaultMessage: "Endpoint",
      }),
      render: (r) => (
        <div style={{ overflowWrap: "anywhere", maxWidth: "24rem" }}>
          <a href={address(r)} target="_blank" rel="noopener noreferrer">
            {address(r)}
          </a>
          <div>
            <Button
              variant="link"
              isInline
              onClick={() => {
                void copy(address(r)).then(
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
                description: "Sandbox services, require",
                defaultMessage: "Require login",
              })
            : makePublic}
        </Button>
      ),
    },
  ];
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
  return (
    <Stack hasGutter style={{ height: "auto" }}>
      <StackItem>
        <Flex
          justifyContent={{ default: "justifyContentSpaceBetween" }}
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
          {headingAction}
        </Flex>
      </StackItem>
      {notice && (
        <StackItem>
          <Alert
            isInline
            variant={notice.failed ? "danger" : "success"}
            title={notice.text}
          />
        </StackItem>
      )}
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
                <Button variant="link" isInline onClick={refresh}>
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
                itemCount={matches.length}
                rows={matches.slice(
                  (page - 1) * state.pageSize,
                  page * state.pageSize,
                )}
                state={{ ...state, page }}
                pageSizeOptions={[10, 20, 50]}
                onStateChange={setState}
                onClearFilters={() => {
                  setState({ ...state, query: "", page: 1 });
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
                    defaultMessage: "Expose a service using the OpenShell CLI.",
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
          <strong style={{ overflowWrap: "anywhere" }}>{selected?.host}</strong>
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
