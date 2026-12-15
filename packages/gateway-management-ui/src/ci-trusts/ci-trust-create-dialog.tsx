import {
  Alert,
  Button,
  Checkbox,
  Form,
  FormGroup,
  FormHelperText,
  FormSelect,
  FormSelectOption,
  HelperText,
  HelperTextItem,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  Radio,
  TextInput,
} from "@patternfly/react-core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type SyntheticEvent, useId, useRef, useState } from "react";
import { type IntlShape, useIntl } from "react-intl";

import {
  buildCiTrustCreateInput,
  type CiEventError,
  ciForgeHasField,
  ciTrustRefusal,
  type CiTrustFormError,
  type CiTrustFormValues,
  type CiTrustRefusal,
  clearHiddenCiTrustFields,
  emptyCiTrustFormValues,
  validateCiTrustForm,
} from "../application/ci-trust-rules";
import type {
  CiForge,
  CiTrustOptions,
  CiTrustRecord,
} from "../application/ci-trust-types";
import { useGatewayLink, useGatewayUi } from "../gateway-ui-provider";
import { messages as commonMessages } from "../messages";
import { ciTrustListQueryRoot, ciTrustOptionsQueryKey } from "./ci-trust-data";
import { CiTrustEventsInput } from "./ci-trust-events-input";
import { ciTrustMessages as messages } from "./ci-trust-messages";

export function ciForgeLabel(
  intl: IntlShape,
  forge: CiForge | undefined,
  fallback: string,
): string {
  if (forge === "github") {
    return intl.formatMessage(messages.forgeGithub);
  }
  if (forge === "gitlab") {
    return intl.formatMessage(messages.forgeGitlab);
  }
  if (forge === "forgejo") {
    return intl.formatMessage(messages.forgeForgejo);
  }
  return fallback;
}

function eventErrorText(intl: IntlShape, error: CiEventError): string {
  switch (error.kind) {
    case "empty":
      return intl.formatMessage(messages.errorEventsEmpty);
    case "too-many":
      return intl.formatMessage(messages.errorEventsTooMany);
    case "duplicate":
      return intl.formatMessage(messages.errorEventsDuplicate, {
        event: error.name,
      });
    case "invalid-name":
      return intl.formatMessage(messages.errorEventsInvalid, {
        event: error.name,
      });
    case "pull-request-target":
      return intl.formatMessage(messages.errorEventsPullRequestTarget);
  }
}

function RegistrationsLink({ children }: { children: React.ReactNode }) {
  const link = useGatewayLink("/repositories");
  return (
    <Button component="a" isInline variant="link" {...link}>
      {children}
    </Button>
  );
}

type FieldErrors = Partial<
  Record<
    "events" | "name" | "projectPath" | "providerId" | "repository" | "role",
    string
  >
>;

const fieldOrder: readonly (keyof FieldErrors)[] = [
  "providerId",
  "name",
  "repository",
  "projectPath",
  "events",
  "role",
];

function fieldErrors(
  intl: IntlShape,
  errors: readonly CiTrustFormError[],
): FieldErrors {
  const result: FieldErrors = {};
  for (const error of errors) {
    if (error.field === "events") {
      result.events = eventErrorText(intl, error.error);
    } else if (error.field === "providerId") {
      result.providerId = intl.formatMessage(messages.errorProviderRequired);
    } else {
      result[error.field] = intl.formatMessage(messages.errorRequired);
    }
  }
  return result;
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

function FieldHelp({ id, text }: { id: string; text: string }) {
  return (
    <FormHelperText>
      <HelperText>
        <HelperTextItem id={id}>{text}</HelperTextItem>
      </HelperText>
    </FormHelperText>
  );
}

/**
 * The create CI trust modal form (WEB-CIT-08, WEB-CIT-09). It shows only the
 * fields of the selected provider's forge, checks the form in the application
 * core before the request, and maps every API refusal to the form while it
 * keeps the values and stays open.
 */
export function CiTrustCreateDialog({
  gatewayId,
  onClose,
  onCreated,
  options,
}: {
  gatewayId: string;
  onClose: () => void;
  onCreated: (trust: CiTrustRecord) => void;
  options: CiTrustOptions;
}) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const queryClient = useQueryClient();
  const baseId = useId();
  const fieldId = (name: string) => `${baseId}-${name}`;
  const titleId = fieldId("title");
  const [values, setValues] = useState<CiTrustFormValues>(() =>
    emptyCiTrustFormValues(options),
  );
  const [errors, setErrors] = useState<FieldErrors>({});
  const [refusal, setRefusal] = useState<CiTrustRefusal>();
  const [nameWasEmpty, setNameWasEmpty] = useState(false);
  const formAlertRef = useRef<HTMLDivElement | null>(null);
  const eventsInputRef = useRef<HTMLInputElement | null>(null);
  const provider = options.providers.find(({ id }) => id === values.providerId);
  const forge = provider?.forge;
  const has = (field: Parameters<typeof ciForgeHasField>[1]) =>
    ciForgeHasField(forge, field);

  const focusField = (field: keyof FieldErrors) => {
    // Focus moves to the first field with an error (WEB-CIT-13).
    globalThis.setTimeout(() => {
      if (field === "events") {
        eventsInputRef.current?.focus();
        return;
      }
      const element =
        field === "role"
          ? document.querySelector<HTMLElement>(
              `input[name="${fieldId("role")}"]`,
            )
          : document.getElementById(fieldId(field));
      element?.focus();
    }, 0);
  };

  const creation = useMutation({
    mutationFn: (input: ReturnType<typeof buildCiTrustCreateInput>) => {
      if (!gateways.createCiTrust) {
        throw new Error("CI trusts are unavailable");
      }
      return gateways.createCiTrust(input);
    },
    onError: (error) => {
      const mapped = ciTrustRefusal(error);
      if (mapped.kind === "event-not-allowed") {
        setErrors({
          events: intl.formatMessage(messages.errorEventsPullRequestTarget),
        });
        setRefusal(undefined);
        focusField("events");
        return;
      }
      if (mapped.kind === "conflict") {
        setErrors({
          name: intl.formatMessage(
            nameWasEmpty
              ? messages.errorDefaultNameInUse
              : messages.errorNameInUse,
          ),
        });
        setRefusal(undefined);
        focusField("name");
        return;
      }
      if (mapped.kind === "denied") {
        void queryClient.invalidateQueries({
          queryKey: ciTrustOptionsQueryKey(gatewayId),
        });
      }
      setErrors({});
      setRefusal(mapped);
      globalThis.setTimeout(() => {
        formAlertRef.current?.focus();
      }, 0);
    },
    onSuccess: async (trust) => {
      onCreated(trust);
      await queryClient.invalidateQueries({
        queryKey: ciTrustListQueryRoot(gatewayId),
      });
    },
    retry: false,
  });
  const isBusy = creation.isPending;

  const update = (patch: Partial<CiTrustFormValues>) => {
    setValues((current) => ({ ...current, ...patch }));
  };

  const submit = (event?: SyntheticEvent) => {
    event?.preventDefault();
    const formErrors = validateCiTrustForm(values, forge);
    if (formErrors.length > 0 || !forge) {
      const next = fieldErrors(intl, formErrors);
      setErrors(next);
      setRefusal(undefined);
      const first = fieldOrder.find((field) => next[field] !== undefined);
      if (first) {
        focusField(first);
      }
      return;
    }
    setErrors({});
    setRefusal(undefined);
    setNameWasEmpty(values.name.trim() === "");
    creation.mutate(buildCiTrustCreateInput(values, forge, gatewayId));
  };

  const refusalText = (value: CiTrustRefusal): React.ReactNode => {
    switch (value.kind) {
      case "field-not-supported":
        return intl.formatMessage(messages.errorFieldNotSupported, {
          key: value.key,
        });
      case "repository-not-registered":
        return intl.formatMessage(messages.errorRepositoryNotRegistered, {
          link: (chunks) => <RegistrationsLink>{chunks}</RegistrationsLink>,
        });
      case "invalid":
        return intl.formatMessage(messages.errorInvalid, {
          reason: value.reason,
        });
      case "denied":
        return intl.formatMessage(messages.errorCreateDenied);
      default:
        return intl.formatMessage(messages.errorCreateFailed);
    }
  };

  const describedBy = (...ids: (string | false | undefined)[]) =>
    ids.filter((value): value is string => Boolean(value)).join(" ") ||
    undefined;

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={isBusy ? undefined : onClose}
      variant={ModalVariant.medium}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.createTitle)}
      />
      <ModalBody>
        <Form id={fieldId("form")} noValidate onSubmit={submit}>
          {refusal ? (
            <div ref={formAlertRef} tabIndex={-1}>
              <Alert
                isInline
                title={intl.formatMessage(messages.formErrorTitle)}
                variant="danger"
              >
                {refusalText(refusal)}
              </Alert>
            </div>
          ) : null}
          <FormGroup
            fieldId={fieldId("providerId")}
            isRequired
            label={intl.formatMessage(messages.fieldProvider)}
          >
            <FormSelect
              aria-describedby={describedBy(
                errors.providerId && fieldId("providerId-error"),
                provider && !provider.ready && fieldId("providerId-help"),
              )}
              id={fieldId("providerId")}
              isDisabled={isBusy}
              onChange={(_event, providerId) => {
                const next = options.providers.find(
                  ({ id }) => id === providerId,
                );
                setValues((current) =>
                  clearHiddenCiTrustFields(
                    { ...current, providerId },
                    next?.forge,
                  ),
                );
                setErrors((current) => ({ ...current, providerId: undefined }));
              }}
              validated={errors.providerId ? "error" : "default"}
              value={values.providerId}
            >
              <FormSelectOption
                isPlaceholder
                label={intl.formatMessage(messages.fieldProviderPlaceholder)}
                value=""
              />
              {options.providers.map((option) => (
                <FormSelectOption
                  key={option.id}
                  label={intl.formatMessage(messages.providerOption, {
                    forge: ciForgeLabel(
                      intl,
                      option.forge,
                      intl.formatMessage(messages.statusUnknown),
                    ),
                    name: option.name,
                  })}
                  value={option.id}
                />
              ))}
            </FormSelect>
            {provider && !provider.ready ? (
              <FieldHelp
                id={fieldId("providerId-help")}
                text={intl.formatMessage(messages.fieldProviderNotReady)}
              />
            ) : null}
            <FieldError
              id={fieldId("providerId-error")}
              message={errors.providerId}
            />
          </FormGroup>
          <FormGroup
            fieldId={fieldId("name")}
            label={intl.formatMessage(messages.fieldName)}
          >
            <TextInput
              aria-describedby={describedBy(
                fieldId("name-help"),
                errors.name && fieldId("name-error"),
              )}
              id={fieldId("name")}
              isDisabled={isBusy}
              onChange={(_event, name) => {
                update({ name });
              }}
              validated={errors.name ? "error" : "default"}
              value={values.name}
            />
            <FieldHelp
              id={fieldId("name-help")}
              text={intl.formatMessage(messages.fieldNameHelp)}
            />
            <FieldError id={fieldId("name-error")} message={errors.name} />
          </FormGroup>
          {has("repository") ? (
            <FormGroup
              fieldId={fieldId("repository")}
              isRequired
              label={intl.formatMessage(messages.fieldRepository)}
            >
              <TextInput
                aria-describedby={describedBy(
                  fieldId("repository-help"),
                  errors.repository && fieldId("repository-error"),
                )}
                id={fieldId("repository")}
                isDisabled={isBusy}
                isRequired
                onChange={(_event, repository) => {
                  update({ repository });
                }}
                validated={errors.repository ? "error" : "default"}
                value={values.repository}
              />
              <FieldHelp
                id={fieldId("repository-help")}
                text={intl.formatMessage(messages.fieldRepositoryHelp)}
              />
              <FieldError
                id={fieldId("repository-error")}
                message={errors.repository}
              />
            </FormGroup>
          ) : null}
          {has("project_path") ? (
            <FormGroup
              fieldId={fieldId("projectPath")}
              isRequired
              label={intl.formatMessage(messages.fieldProjectPath)}
            >
              <TextInput
                aria-describedby={describedBy(
                  fieldId("projectPath-help"),
                  errors.projectPath && fieldId("projectPath-error"),
                )}
                id={fieldId("projectPath")}
                isDisabled={isBusy}
                isRequired
                onChange={(_event, projectPath) => {
                  update({ projectPath });
                }}
                validated={errors.projectPath ? "error" : "default"}
                value={values.projectPath}
              />
              <FieldHelp
                id={fieldId("projectPath-help")}
                text={intl.formatMessage(messages.fieldProjectPathHelp)}
              />
              <FieldError
                id={fieldId("projectPath-error")}
                message={errors.projectPath}
              />
            </FormGroup>
          ) : null}
          {has("ref") ? (
            <FormGroup
              fieldId={fieldId("ref")}
              label={intl.formatMessage(messages.fieldRef)}
            >
              <TextInput
                aria-describedby={fieldId("ref-help")}
                id={fieldId("ref")}
                isDisabled={isBusy}
                onChange={(_event, ref) => {
                  update({ ref });
                }}
                value={values.ref}
              />
              <FieldHelp
                id={fieldId("ref-help")}
                text={intl.formatMessage(messages.fieldRefHelp)}
              />
            </FormGroup>
          ) : null}
          {has("ref_protected") ? (
            <FormGroup fieldId={fieldId("refProtected")}>
              <Checkbox
                id={fieldId("refProtected")}
                isChecked={values.refProtected}
                isDisabled={isBusy}
                label={intl.formatMessage(messages.fieldRefProtected)}
                onChange={(_event, refProtected) => {
                  update({ refProtected });
                }}
              />
            </FormGroup>
          ) : null}
          {has("workflow_ref") ? (
            <FormGroup
              fieldId={fieldId("workflowRef")}
              label={intl.formatMessage(messages.fieldWorkflow)}
            >
              <TextInput
                aria-describedby={fieldId("workflowRef-help")}
                id={fieldId("workflowRef")}
                isDisabled={isBusy}
                onChange={(_event, workflowRef) => {
                  update({ workflowRef });
                }}
                value={values.workflowRef}
              />
              <FieldHelp
                id={fieldId("workflowRef-help")}
                text={intl.formatMessage(messages.fieldWorkflowHelp)}
              />
            </FormGroup>
          ) : null}
          {has("environment") ? (
            <FormGroup
              fieldId={fieldId("environment")}
              label={intl.formatMessage(messages.fieldEnvironment)}
            >
              <TextInput
                aria-describedby={fieldId("environment-help")}
                id={fieldId("environment")}
                isDisabled={isBusy}
                onChange={(_event, environment) => {
                  update({ environment });
                }}
                value={values.environment}
              />
              <FieldHelp
                id={fieldId("environment-help")}
                text={intl.formatMessage(messages.fieldEnvironmentHelp)}
              />
            </FormGroup>
          ) : null}
          {has("events") ? (
            <FormGroup
              fieldId={fieldId("eventsMode")}
              isStack
              label={intl.formatMessage(messages.fieldEvents)}
              role="radiogroup"
            >
              <Radio
                id={fieldId("events-default")}
                isChecked={values.eventsMode === "default"}
                isDisabled={isBusy}
                label={intl.formatMessage(messages.eventsDefault)}
                name={fieldId("eventsMode")}
                onChange={() => {
                  update({ eventsMode: "default" });
                  setErrors((current) => ({ ...current, events: undefined }));
                }}
              />
              <Radio
                id={fieldId("events-choose")}
                isChecked={values.eventsMode === "choose"}
                isDisabled={isBusy}
                label={intl.formatMessage(messages.eventsChoose)}
                name={fieldId("eventsMode")}
                onChange={() => {
                  update({ eventsMode: "choose" });
                }}
              />
            </FormGroup>
          ) : null}
          {has("events") && values.eventsMode === "choose" ? (
            <FormGroup
              fieldId={fieldId("events")}
              isRequired
              label={intl.formatMessage(messages.eventsInput)}
            >
              <CiTrustEventsInput
                describedBy={describedBy(
                  fieldId("events-help"),
                  errors.events && fieldId("events-error"),
                )}
                events={values.events}
                id={fieldId("events")}
                inputRef={eventsInputRef}
                isDisabled={isBusy}
                isInvalid={errors.events !== undefined}
                onChange={(events) => {
                  update({ events });
                }}
              />
              <FieldHelp
                id={fieldId("events-help")}
                text={intl.formatMessage(messages.eventsInputHelp)}
              />
              <FieldError
                id={fieldId("events-error")}
                message={errors.events}
              />
            </FormGroup>
          ) : null}
          <FormGroup
            fieldId={fieldId("role")}
            isRequired
            isStack
            label={intl.formatMessage(messages.fieldRole)}
            role="radiogroup"
          >
            {options.allowedRoles.map((role) => (
              <Radio
                description={
                  role === "openshell-admin"
                    ? intl.formatMessage(messages.roleAdminDescription)
                    : role === "openshell-user"
                      ? intl.formatMessage(messages.roleUserDescription)
                      : undefined
                }
                id={fieldId(`role-${role}`)}
                isChecked={values.role === role}
                isDisabled={isBusy}
                key={role}
                label={role}
                name={fieldId("role")}
                onChange={() => {
                  update({ role });
                }}
              />
            ))}
            <FieldError id={fieldId("role-error")} message={errors.role} />
          </FormGroup>
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button
          form={fieldId("form")}
          isDisabled={isBusy}
          isLoading={isBusy}
          spinnerAriaValueText={intl.formatMessage(messages.creating)}
          type="submit"
          variant="primary"
        >
          {intl.formatMessage(messages.create)}
        </Button>
        <Button isDisabled={isBusy} onClick={onClose} variant="link">
          {intl.formatMessage(commonMessages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
