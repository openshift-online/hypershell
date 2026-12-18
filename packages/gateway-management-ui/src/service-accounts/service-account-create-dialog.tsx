import { zodResolver } from "@hookform/resolvers/zod";
import {
  Alert,
  Button,
  Checkbox,
  Content,
  Form,
  FormGroup,
  FormHelperText,
  HelperText,
  HelperTextItem,
  MenuToggle,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  Select,
  SelectList,
  SelectOption,
  Stack,
  StackItem,
  TextArea,
  TextInput,
} from "@patternfly/react-core";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Controller, useForm, useWatch } from "react-hook-form";
import { useIntl } from "react-intl";
import { z } from "zod";

import {
  GatewayOperationError,
  type OpenShellGatewayServiceAccountCapabilities,
  type OpenShellGatewayServiceAccountCreateResult,
  type OpenShellGatewayServiceAccountRecord,
  type OpenShellGatewayServiceAccountRole,
} from "../application/gateway-types";
import type { DefaultWorkspaceHandoff } from "../access/default-workspace-observation";
import { useGatewayUi } from "../gateway-ui-provider";
import { messages } from "../messages";
import { formatDateTime } from "../shared/date-format";
import {
  isServiceAccountDefaultWorkspacePending,
  serviceAccountDefaultWorkspaceRefreshMilliseconds,
  serviceAccountListQueryRoot,
  serviceAccountQueryKey,
} from "./service-account-data";
import { ServiceAccountSetupView } from "./service-account-setup";

/**
 * How a deferred navigation resolves once the user answers the loss
 * confirmation: `onConfirm` resumes it, `onCancel` abandons it (and, for a
 * router-level blocker, must reset the blocker so future navigation still works).
 */
export interface ServiceAccountLeaveDecision {
  onCancel: () => void;
  onConfirm: () => void;
}

/**
 * Consulted before any navigation that would unmount this dialog: an in-app tab
 * switch, a SPA route change, or browser Back/Forward. `shouldBlock` is a pure,
 * side-effect-free predicate (a create mutation is pending, or a one-time secret
 * has not been acknowledged) so a router blocker may call it repeatedly.
 * `confirmLeave` surfaces the loss confirmation and resolves the deferred
 * navigation through the supplied decision. The browser's native prompt still
 * covers full-page reload and tab close independently.
 */
export interface ServiceAccountLeaveGuard {
  confirmLeave: (decision: ServiceAccountLeaveDecision) => void;
  shouldBlock: () => boolean;
}

interface ServiceAccountFormValues {
  addToDefaultWorkspace: boolean;
  description: string;
  expirationSeconds: string;
  name: string;
  role: string;
}

interface ServiceAccountFormOutput {
  addToDefaultWorkspace: boolean;
  description: string;
  expirationSeconds: number;
  name: string;
  role: OpenShellGatewayServiceAccountRole;
}

const expirationDays = [30, 60, 90] as const;

function expirationOptions(
  capabilities: OpenShellGatewayServiceAccountCapabilities,
): { days: number; seconds: number }[] {
  const { maximumSeconds, minimumSeconds } = capabilities.expirationPolicy;
  return expirationDays
    .map((days) => ({ days, seconds: days * 86_400 }))
    .filter(
      ({ seconds }) => seconds >= minimumSeconds && seconds <= maximumSeconds,
    );
}

function FieldError({ id, message }: { id: string; message?: string }) {
  return message ? (
    <FormHelperText>
      <HelperText>
        <HelperTextItem id={id} variant="error">
          {message}
        </HelperTextItem>
      </HelperText>
    </FormHelperText>
  ) : null;
}

/**
 * Follows the default-workspace membership of a created openshell-user account
 * while it is `pending`, so the setup result follows the state (WEB-GLIS-19).
 * It reads the account every few seconds and stops when the state is `ready`
 * or `failed`, on a read error, or when the dialog closes. The one-time secret
 * never enters this query; it stays in the creation handoff.
 */
function useCreatedAccount(
  gatewayId: string,
  created: OpenShellGatewayServiceAccountRecord | undefined,
): OpenShellGatewayServiceAccountRecord | undefined {
  const { gateways } = useGatewayUi();
  const follow = useQuery({
    enabled:
      created !== undefined && isServiceAccountDefaultWorkspacePending(created),
    queryFn: ({ signal }) =>
      gateways.getOpenShellGatewayServiceAccount(
        gatewayId,
        created?.id ?? "",
        signal,
      ),
    queryKey: serviceAccountQueryKey(gatewayId, created?.id ?? ""),
    refetchInterval: (query) =>
      query.state.status === "error" ||
      (query.state.data !== undefined &&
        !isServiceAccountDefaultWorkspacePending(
          query.state.data.serviceAccount,
        ))
        ? false
        : serviceAccountDefaultWorkspaceRefreshMilliseconds,
    refetchOnWindowFocus: false,
    retry: false,
  });
  // Until the account is read again, the creation response gives the state.
  const current = follow.data?.serviceAccount;
  return created && current?.id === created.id ? current : created;
}

export function ServiceAccountCreateDialog({
  capabilities,
  gatewayId,
  isOpen,
  onClose,
  onMembershipFollow,
  registerLeaveGuard,
}: {
  capabilities: OpenShellGatewayServiceAccountCapabilities;
  gatewayId: string;
  isOpen: boolean;
  /**
   * Called when the dialog closes. After a creation, `handoff` carries the
   * default-workspace membership state that the setup result last showed, so
   * the tab does not report the same outcome again (WEB-GLIS-18).
   */
  onClose: (handoff?: DefaultWorkspaceHandoff) => void;
  /**
   * Called with the created account's ID before the list refreshes, so the
   * tab holds back its membership toast while this dialog reports it.
   */
  onMembershipFollow?: (accountId: string) => void;
  registerLeaveGuard?: (guard: ServiceAccountLeaveGuard | null) => void;
}) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const queryClient = useQueryClient();
  const [currentTime, setCurrentTime] = useState(() => Date.now());
  const [handoff, setHandoff] =
    useState<OpenShellGatewayServiceAccountCreateResult>();
  const [isAcknowledged, setIsAcknowledged] = useState(false);
  const [isConfirmingLoss, setIsConfirmingLoss] = useState(false);
  const [isExpirationOpen, setIsExpirationOpen] = useState(false);
  const [isRoleOpen, setIsRoleOpen] = useState(false);
  const [skippedDefaultWorkspace, setSkippedDefaultWorkspace] = useState(false);
  const titleId = useId();
  const options = useMemo(
    () => expirationOptions(capabilities),
    [capabilities],
  );
  const defaultExpirationSeconds =
    options.find(
      ({ seconds }) => seconds === capabilities.expirationPolicy.defaultSeconds,
    )?.seconds ?? options.at(-1)?.seconds;
  const required = intl.formatMessage(messages.requiredField);
  const schema = useMemo(
    () =>
      z.object({
        addToDefaultWorkspace: z.boolean(),
        description: z.string(),
        expirationSeconds: z
          .string()
          .transform(Number)
          .refine(
            (value) => options.some(({ seconds }) => seconds === value),
            required,
          ),
        name: z.string().trim().min(1, required),
        role: z
          .string()
          .refine(
            (value): value is OpenShellGatewayServiceAccountRole =>
              capabilities.allowedRoles.includes(
                value as OpenShellGatewayServiceAccountRole,
              ),
            required,
          ),
      }),
    [capabilities, options, required],
  );
  const { control, handleSubmit } = useForm<
    ServiceAccountFormValues,
    undefined,
    ServiceAccountFormOutput
  >({
    defaultValues: {
      addToDefaultWorkspace: true,
      description: "",
      expirationSeconds: defaultExpirationSeconds
        ? String(defaultExpirationSeconds)
        : "",
      name: "",
      role: capabilities.allowedRoles.includes("openshell-user")
        ? "openshell-user"
        : (capabilities.allowedRoles[0] ?? "openshell-user"),
    },
    resolver: zodResolver(schema),
  });
  const selectedExpiration = Number(
    useWatch({ control, name: "expirationSeconds" }),
  );
  const selectedExpirationText = useWatch({
    control,
    name: "expirationSeconds",
  });
  const selectedName = useWatch({ control, name: "name" });
  const selectedRole = useWatch({ control, name: "role" });
  const selectedExpirationDays = options.find(
    ({ seconds }) => seconds === selectedExpiration,
  )?.days;
  const expiration = new Date(currentTime + selectedExpiration * 1000);
  useEffect(() => {
    if (!isOpen || handoff) {
      return;
    }
    const interval = window.setInterval(() => {
      setCurrentTime(Date.now());
    }, 30_000);
    return () => {
      window.clearInterval(interval);
    };
  }, [handoff, isOpen]);
  const creation = useMutation({
    gcTime: 0,
    mutationFn: async (values: ServiceAccountFormOutput) => {
      const result = await gateways.createOpenShellGatewayServiceAccount(
        gatewayId,
        {
          ...(values.description.trim()
            ? { description: values.description.trim() }
            : {}),
          expiresAt: new Date(
            Date.now() + values.expirationSeconds * 1000,
          ).toISOString(),
          name: values.name,
          role: values.role,
          skipDefaultWorkspaceBootstrap: !values.addToDefaultWorkspace,
        },
      );
      setSkippedDefaultWorkspace(!values.addToDefaultWorkspace);
      // The mutation resolves with void. The one-time secret therefore never
      // becomes TanStack mutation data; it exists only in this mounted view.
      setHandoff(result);
      onMembershipFollow?.(result.serviceAccount.id);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: serviceAccountListQueryRoot(gatewayId),
      });
    },
    retry: false,
  });

  const createdAccount = useCreatedAccount(
    gatewayId,
    isOpen ? handoff?.serviceAccount : undefined,
  );

  // A create request in flight, or a one-time secret that has not been
  // acknowledged, represents work that cannot be recovered once it is
  // discarded. Both the browser-level and in-app navigation guards below key off
  // this single fact.
  const isProtected =
    creation.isPending || (handoff !== undefined && !isAcknowledged);
  const isProtectedRef = useRef(isProtected);
  const pendingLeaveRef = useRef<ServiceAccountLeaveDecision | null>(null);
  useEffect(() => {
    isProtectedRef.current = isProtected;
  }, [isProtected]);

  // Refresh, tab close, and hard navigation bypass the Modal close handler, so
  // arm the browser's native "leave site?" prompt while the secret is at risk.
  // Calling preventDefault is the standard signal that triggers the prompt.
  useEffect(() => {
    if (!isProtected) {
      return;
    }
    const handleBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener("beforeunload", handleBeforeUnload);
    return () => {
      window.removeEventListener("beforeunload", handleBeforeUnload);
    };
  }, [isProtected]);

  // In-app navigation (a detail tab switch, a SPA route change, or browser
  // Back/Forward) unmounts this dialog without ever reaching requestClose.
  // Publish a guard so the host tab switcher and the route-level blocker can
  // both defer the navigation, surface the existing loss confirmation, and
  // resolve only on the user's answer.
  const leaveGuard = useMemo<ServiceAccountLeaveGuard>(
    () => ({
      confirmLeave: (decision) => {
        pendingLeaveRef.current = decision;
        setIsConfirmingLoss(true);
      },
      shouldBlock: () => isProtectedRef.current,
    }),
    [],
  );
  useEffect(() => {
    if (!registerLeaveGuard) {
      return;
    }
    registerLeaveGuard(leaveGuard);
    return () => {
      registerLeaveGuard(null);
    };
  }, [registerLeaveGuard, leaveGuard]);

  const clearAndClose = () => {
    const shownAccount = handoff
      ? (createdAccount ?? handoff.serviceAccount)
      : undefined;
    setHandoff(undefined);
    setIsAcknowledged(false);
    setIsConfirmingLoss(false);
    setIsExpirationOpen(false);
    setIsRoleOpen(false);
    creation.reset();
    setSkippedDefaultWorkspace(false);
    onClose(
      shownAccount
        ? {
            key: shownAccount.id,
            state:
              shownAccount.role === "openshell-user"
                ? shownAccount.defaultWorkspace
                : undefined,
          }
        : undefined,
    );
  };
  const requestClose = () => {
    if (handoff && !isAcknowledged) {
      setIsConfirmingLoss(true);
      return;
    }
    clearAndClose();
  };
  const submit = handleSubmit((values) => {
    creation.mutate(values);
  });
  const creationError =
    creation.error instanceof GatewayOperationError
      ? creation.error
      : undefined;
  const creationDenied = creationError?.kind === "denied";
  const uncertainFailure =
    creation.isError &&
    (!creationError || ["unavailable", "unknown"].includes(creationError.kind));
  const nameExistsFailure =
    creationError?.code === "service-account-name-exists";

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen={isOpen}
      onClose={creation.isPending ? undefined : requestClose}
      variant={ModalVariant.large}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(
          isConfirmingLoss
            ? messages.leaveWithoutSecretTitle
            : handoff
              ? messages.serviceAccountSetupTitle
              : messages.createServiceAccount,
          handoff
            ? { serviceAccountName: handoff.serviceAccount.name }
            : undefined,
        )}
        titleIconVariant={isConfirmingLoss ? "warning" : undefined}
      />
      <ModalBody>
        {isConfirmingLoss ? (
          <Content component="p">
            {intl.formatMessage(messages.leaveWithoutSecretBody)}
          </Content>
        ) : handoff ? (
          <ServiceAccountSetupView
            account={createdAccount ?? handoff.serviceAccount}
            clientSecret={handoff.credential.clientSecret}
            connection={handoff.credential}
            isAcknowledged={isAcknowledged}
            onAcknowledgedChange={setIsAcknowledged}
            skippedDefaultWorkspace={skippedDefaultWorkspace}
          />
        ) : (
          <Form
            aria-label={intl.formatMessage(messages.createServiceAccount)}
            onSubmit={(event) => void submit(event)}
          >
            <Stack hasGutter>
              {creation.isError ? (
                <StackItem>
                  <Alert
                    isInline
                    title={intl.formatMessage(
                      uncertainFailure
                        ? messages.serviceAccountCreateUncertain
                        : nameExistsFailure
                          ? messages.serviceAccountNameExists
                          : messages.serviceAccountCreateError,
                    )}
                    variant={uncertainFailure ? "warning" : "danger"}
                  >
                    {intl.formatMessage(
                      uncertainFailure
                        ? messages.serviceAccountCreateUncertainBody
                        : nameExistsFailure
                          ? messages.serviceAccountNameExistsBody
                          : creationDenied
                            ? messages.serviceAccountCreateDenied
                            : messages.serviceAccountCreateErrorBody,
                    )}
                  </Alert>
                </StackItem>
              ) : null}
              <StackItem>
                <Controller
                  control={control}
                  name="name"
                  render={({ field, fieldState }) => (
                    <FormGroup
                      fieldId="service-account-name"
                      isRequired
                      label={intl.formatMessage(messages.serviceAccountName)}
                    >
                      <TextInput
                        aria-describedby={
                          field.value.trim() === "" || fieldState.error
                            ? "service-account-name-error"
                            : undefined
                        }
                        id="service-account-name"
                        isDisabled={creation.isPending}
                        isRequired
                        onBlur={field.onBlur}
                        onChange={(_event, value) => {
                          field.onChange(value);
                        }}
                        validated={fieldState.error ? "error" : "default"}
                        value={field.value}
                      />
                      <FieldError
                        id="service-account-name-error"
                        message={
                          fieldState.error?.message ??
                          (field.value.trim() === "" ? required : undefined)
                        }
                      />
                    </FormGroup>
                  )}
                />
              </StackItem>
              <StackItem>
                <Controller
                  control={control}
                  name="description"
                  render={({ field }) => (
                    <FormGroup
                      fieldId="service-account-description"
                      label={intl.formatMessage(
                        messages.serviceAccountDescription,
                      )}
                    >
                      <TextArea
                        id="service-account-description"
                        isDisabled={creation.isPending}
                        onBlur={field.onBlur}
                        onChange={(_event, value) => {
                          field.onChange(value);
                        }}
                        value={field.value}
                      />
                    </FormGroup>
                  )}
                />
              </StackItem>
              <StackItem>
                <Controller
                  control={control}
                  name="role"
                  render={({ field, fieldState }) => (
                    <FormGroup
                      fieldId="service-account-role"
                      isRequired
                      label={intl.formatMessage(messages.serviceAccountRole)}
                    >
                      <Select
                        id="service-account-role"
                        isOpen={isRoleOpen}
                        onOpenChange={setIsRoleOpen}
                        onSelect={(_event, value) => {
                          if (
                            typeof value === "string" &&
                            capabilities.allowedRoles.includes(
                              value as OpenShellGatewayServiceAccountRole,
                            )
                          ) {
                            field.onChange(value);
                          }
                          setIsRoleOpen(false);
                        }}
                        selected={field.value}
                        toggle={(toggleRef) => (
                          <MenuToggle
                            aria-describedby={
                              fieldState.error
                                ? "service-account-role-error"
                                : undefined
                            }
                            aria-label={intl.formatMessage(
                              messages.serviceAccountRole,
                            )}
                            isDisabled={creation.isPending}
                            isExpanded={isRoleOpen}
                            isFullWidth
                            onClick={() => {
                              setIsRoleOpen((open) => !open);
                            }}
                            ref={toggleRef}
                            status={fieldState.error ? "danger" : undefined}
                          >
                            {field.value}
                          </MenuToggle>
                        )}
                      >
                        <SelectList>
                          {capabilities.allowedRoles.map((role) => (
                            <SelectOption
                              description={intl.formatMessage(
                                role === "openshell-admin"
                                  ? messages.openshellAdminRoleDescription
                                  : messages.openshellUserRoleDescription,
                              )}
                              isSelected={field.value === role}
                              key={role}
                              value={role}
                            >
                              {role}
                            </SelectOption>
                          ))}
                        </SelectList>
                      </Select>
                      <FieldError
                        id="service-account-role-error"
                        message={fieldState.error?.message}
                      />
                    </FormGroup>
                  )}
                />
              </StackItem>
              {selectedRole === "openshell-user" ? (
                <StackItem>
                  <Controller
                    control={control}
                    name="addToDefaultWorkspace"
                    render={({ field }) => (
                      <>
                        <Checkbox
                          id="service-account-default-workspace"
                          isChecked={field.value}
                          label={intl.formatMessage(
                            messages.serviceAccountDefaultWorkspaceLabel,
                          )}
                          onChange={(_event, checked) => {
                            field.onChange(checked);
                          }}
                        />
                        <FormHelperText>
                          <HelperText>
                            <HelperTextItem>
                              {intl.formatMessage(
                                messages.defaultWorkspaceHelp,
                              )}
                            </HelperTextItem>
                          </HelperText>
                        </FormHelperText>
                      </>
                    )}
                  />
                </StackItem>
              ) : null}
              <StackItem>
                <Controller
                  control={control}
                  name="expirationSeconds"
                  render={({ field, fieldState }) => {
                    const describedBy = `service-account-expiration-preview service-account-token-lifetime-note${
                      fieldState.error
                        ? " service-account-expiration-error"
                        : ""
                    }`;
                    return (
                      <FormGroup
                        fieldId="service-account-expiration"
                        isRequired
                        label={intl.formatMessage(messages.expiration)}
                      >
                        <Select
                          id="service-account-expiration"
                          isOpen={isExpirationOpen}
                          onOpenChange={setIsExpirationOpen}
                          onSelect={(_event, value) => {
                            if (
                              typeof value === "string" &&
                              options.some(
                                ({ seconds }) => String(seconds) === value,
                              )
                            ) {
                              field.onChange(value);
                            }
                            setIsExpirationOpen(false);
                          }}
                          selected={field.value}
                          toggle={(toggleRef) => (
                            <MenuToggle
                              aria-describedby={describedBy}
                              aria-label={intl.formatMessage(
                                messages.expiration,
                              )}
                              isDisabled={creation.isPending}
                              isExpanded={isExpirationOpen}
                              isFullWidth
                              onClick={() => {
                                setIsExpirationOpen((open) => !open);
                              }}
                              ref={toggleRef}
                              status={fieldState.error ? "danger" : undefined}
                            >
                              {selectedExpirationDays
                                ? intl.formatMessage(
                                    messages.serviceAccountExpirationOption,
                                    { days: selectedExpirationDays },
                                  )
                                : ""}
                            </MenuToggle>
                          )}
                        >
                          <SelectList>
                            {options.map(({ days, seconds }) => (
                              <SelectOption
                                isSelected={field.value === String(seconds)}
                                key={seconds}
                                value={String(seconds)}
                              >
                                {intl.formatMessage(
                                  messages.serviceAccountExpirationOption,
                                  { days },
                                )}
                              </SelectOption>
                            ))}
                          </SelectList>
                        </Select>
                        <HelperText>
                          <HelperTextItem id="service-account-expiration-preview">
                            {intl.formatMessage(
                              messages.serviceAccountExpiresPreview,
                              { expiration: formatDateTime(intl, expiration) },
                            )}
                          </HelperTextItem>
                          <HelperTextItem id="service-account-token-lifetime-note">
                            {intl.formatMessage(
                              messages.serviceAccountTokenLifetimeNote,
                            )}
                          </HelperTextItem>
                        </HelperText>
                        <FieldError
                          id="service-account-expiration-error"
                          message={fieldState.error?.message}
                        />
                      </FormGroup>
                    );
                  }}
                />
              </StackItem>
            </Stack>
          </Form>
        )}
      </ModalBody>
      <ModalFooter>
        {isConfirmingLoss ? (
          <>
            <Button
              onClick={() => {
                const decision = pendingLeaveRef.current;
                pendingLeaveRef.current = null;
                clearAndClose();
                decision?.onConfirm();
              }}
              variant="danger"
            >
              {intl.formatMessage(messages.leaveSetup)}
            </Button>
            <Button
              onClick={() => {
                const decision = pendingLeaveRef.current;
                pendingLeaveRef.current = null;
                setIsConfirmingLoss(false);
                decision?.onCancel();
              }}
              variant="link"
            >
              {intl.formatMessage(messages.returnToSetup)}
            </Button>
          </>
        ) : handoff ? (
          <Button
            isDisabled={!isAcknowledged}
            onClick={clearAndClose}
            variant="primary"
          >
            {intl.formatMessage(messages.finishSetup)}
          </Button>
        ) : (
          <>
            <Button
              isDisabled={
                selectedName.trim() === "" ||
                !capabilities.allowedRoles.includes(
                  selectedRole as OpenShellGatewayServiceAccountRole,
                ) ||
                !options.some(
                  ({ seconds }) => String(seconds) === selectedExpirationText,
                ) ||
                creationDenied ||
                creation.isPending
              }
              isLoading={creation.isPending}
              onClick={() => {
                void submit();
              }}
              spinnerAriaValueText={intl.formatMessage(
                messages.creatingServiceAccount,
              )}
              variant="primary"
            >
              {intl.formatMessage(messages.createServiceAccount)}
            </Button>
            <Button
              isDisabled={creation.isPending}
              onClick={requestClose}
              variant="link"
            >
              {intl.formatMessage(messages.cancel)}
            </Button>
          </>
        )}
      </ModalFooter>
    </Modal>
  );
}
