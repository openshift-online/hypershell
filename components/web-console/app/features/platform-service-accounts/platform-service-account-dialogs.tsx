import {
  AlertModalHeader,
  CommandBlock,
  externalLinkUrls,
  SecretValueField,
  shellArgument,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  Button,
  ClipboardCopy,
  Content,
  ExpandableSection,
  Form,
  FormGroup,
  FormHelperText,
  HelperText,
  HelperTextItem,
  List,
  ListItem,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  Spinner,
  Stack,
  StackItem,
  TextArea,
  TextInput,
  Title,
} from "@patternfly/react-core";
import { ExternalLinkAltIcon } from "@patternfly/react-icons";
import { Table, Tbody, Td, Th, Thead, Tr } from "@patternfly/react-table";
import { useId, useState } from "react";
import { useIntl, type IntlShape, type MessageDescriptor } from "react-intl";
import { Link } from "react-router";

import {
  isPlatformServiceAccountCostCenter,
  isRepositoryManagedPlatformServiceAccount,
  type PlatformServiceAccount,
  type PlatformServiceAccountCreateInput,
  type PlatformServiceAccountDeleteOutcome,
  type PlatformServiceAccountGateway,
  type PlatformServiceAccountGatewayRole,
  type PlatformServiceAccountSecretResult,
  type PlatformServiceAccountSoleOwnerRefusal,
  type PlatformServiceAccountUpdateInput,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { buildPlatformServiceAccountLoginCommand } from "./platform-service-account-details-tab";
import { platformServiceAccountDialogMessages as messages } from "./platform-service-account-dialog-messages";
import {
  hasPlatformServiceAccountErrorCode,
  isPlatformServiceAccountRepositoryRefusal,
  platformServiceAccountError,
  platformServiceAccountFederationOnlyCode,
} from "./platform-service-account-errors";
import { PlatformServiceAccountSourceFile } from "./platform-service-account-source-file";
import { usePlatformServiceAccountToasts } from "./platform-service-account-toasts";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import {
  useCreatePlatformServiceAccount,
  useDeletePlatformServiceAccount,
  useForgetPlatformServiceAccount,
  useInvalidatePlatformServiceAccount,
  usePlatformServiceAccountDeleteChecks,
  useRegeneratePlatformServiceAccountSecret,
  useTogglePlatformServiceAccount,
  useUpdatePlatformServiceAccount,
} from "./use-platform-service-account-mutations";

export type PlatformServiceAccountDialogRequest =
  | { kind: "create" }
  | {
      account: PlatformServiceAccount;
      kind: "delete" | "disable" | "edit" | "regenerate";
    };

/**
 * Why a dialog closed. `deleted` means the account was deleted or its delete
 * was accepted, so its row can leave the list (WEB-PSA-23 focus handling).
 */
export type PlatformServiceAccountDialogCloseReason = "deleted";

type FieldName = "costCenter" | "description" | "name";

interface FormValues {
  costCenter: string;
  description: string;
  name: string;
}

type FieldErrors = Partial<Record<FieldName, string>>;

interface DialogAlert {
  body?: string;
  /**
   * The repository-managed account whose source file links follow the body
   * (WEB-PSA-25).
   */
  sourceAccount?: PlatformServiceAccount;
  title: string;
  variant: "danger" | "warning";
}

const nameExistsCode = "service_account_name_exists";
const notMutableCode = "service_account_not_mutable";
const fieldOrder: readonly FieldName[] = ["name", "description", "costCenter"];
const emptyValues: FormValues = { costCenter: "", description: "", name: "" };
const apiUrlMarker = "HYPERSHELL_API_URL";
const apiUrlMarkers: readonly string[] = [apiUrlMarker];
const defaultApiUrl = externalLinkUrls.hyperShellApiUrlPlaceholder;

function defaultDetailHref(accountId: string): string {
  return `/platform-service-accounts/${encodeURIComponent(accountId)}`;
}

function fieldId(prefix: string, field: FieldName): string {
  return `${prefix}-${field}`;
}

function focusField(prefix: string, field: FieldName): void {
  document.getElementById(fieldId(prefix, field))?.focus();
}

function firstInvalidField(errors: FieldErrors): FieldName | undefined {
  return fieldOrder.find((field) => errors[field] !== undefined);
}

function validateAccountForm(intl: IntlShape, values: FormValues): FieldErrors {
  const errors: FieldErrors = {};
  const name = values.name.trim();
  if (name.length === 0) {
    errors.name = intl.formatMessage(messages.errorNameRequired);
  } else if (name.length > 128) {
    errors.name = intl.formatMessage(messages.errorNameTooLong);
  }
  if (values.description.length > 1024) {
    errors.description = intl.formatMessage(messages.errorDescriptionTooLong);
  }
  if (
    values.costCenter !== "" &&
    !isPlatformServiceAccountCostCenter(values.costCenter)
  ) {
    errors.costCenter = intl.formatMessage(messages.errorCostCenterFormat);
  }
  return errors;
}

/** The field an API validation message is about, when it can be told. */
function fieldForReason(reason: string): FieldName | undefined {
  const text = reason.toLowerCase();
  if (text.includes("cost_center") || text.includes("cost center")) {
    return "costCenter";
  }
  if (text.includes("description")) {
    return "description";
  }
  return text.includes("name") ? "name" : undefined;
}

function fieldLabel(intl: IntlShape, field: FieldName): string {
  switch (field) {
    case "name":
      return intl.formatMessage(messages.fieldName);
    case "description":
      return intl.formatMessage(messages.fieldDescription);
    case "costCenter":
      return intl.formatMessage(messages.fieldCostCenter);
  }
}

function gatewayRoleLabel(
  intl: IntlShape,
  role: PlatformServiceAccountGatewayRole,
): string {
  switch (role) {
    case "owner":
      return intl.formatMessage(sharedMessages.roleOwner);
    case "admin":
      return intl.formatMessage(sharedMessages.roleAdmin);
    case "user":
      return intl.formatMessage(sharedMessages.roleUser);
  }
}

/** The alert for `403` and `404`, which every dialog maps the same way. */
function deniedOrGoneAlert(
  intl: IntlShape,
  error: unknown,
): DialogAlert | undefined {
  const kind = platformServiceAccountError(error)?.kind;
  if (kind === "denied") {
    return {
      body: intl.formatMessage(sharedMessages.deniedOperation),
      title: intl.formatMessage(messages.errorDeniedTitle),
      variant: "danger",
    };
  }
  if (kind === "not-found") {
    return {
      body: intl.formatMessage(sharedMessages.accountGone),
      title: intl.formatMessage(messages.errorAccountGoneTitle),
      variant: "danger",
    };
  }
  return undefined;
}

/**
 * The alert for a refusal of a change to a repository-managed account
 * (WEB-PSA-25): `409 service_account_managed_by_repository` or
 * `409 service_account_federation_only`. Refreshes the account, whose menus
 * then show the actions as disabled. The managed refusal links the declaring
 * file of the account after its text.
 */
function repositoryRefusalAlert(
  intl: IntlShape,
  error: unknown,
  invalidate: (accountId?: string) => Promise<void>,
  account: PlatformServiceAccount,
): DialogAlert | undefined {
  if (!isPlatformServiceAccountRepositoryRefusal(error)) {
    return undefined;
  }
  void invalidate(account.id);
  const federationOnly = hasPlatformServiceAccountErrorCode(
    error,
    platformServiceAccountFederationOnlyCode,
  );
  return {
    body: intl.formatMessage(
      federationOnly
        ? sharedMessages.repositoryFederationOnlyRefusal
        : sharedMessages.repositoryManagedRefusal,
    ),
    sourceAccount: federationOnly ? undefined : account,
    title: intl.formatMessage(sharedMessages.repositoryRefusalTitle),
    variant: "danger",
  };
}

/**
 * The warning for a request that got no response: the outcome is unknown, so
 * the dialog must not claim that nothing changed. Refreshes the list and the
 * account so the user can check it.
 */
function unknownOutcomeAlert(
  intl: IntlShape,
  error: unknown,
  body: MessageDescriptor,
  invalidate: (accountId?: string) => Promise<void>,
  accountId: string,
): DialogAlert | undefined {
  if (!platformServiceAccountError(error)?.noResponse) {
    return undefined;
  }
  void invalidate(accountId);
  return {
    body: intl.formatMessage(body),
    title: intl.formatMessage(messages.unknownOutcomeTitle),
    variant: "warning",
  };
}

function DialogAlertView({ alert }: { alert: DialogAlert | undefined }) {
  return alert ? (
    <Alert isInline title={alert.title} variant={alert.variant}>
      {alert.body}
      {alert.sourceAccount ? (
        <PlatformServiceAccountSourceFile account={alert.sourceAccount} />
      ) : null}
    </Alert>
  ) : null;
}

/**
 * Cost center helper text with the optional lookup link (WEB-PSA-10). The
 * link uses the external-link treatment and opens in a new tab.
 */
export function PlatformServiceAccountCostCenterHelp({
  lookupUrl,
}: {
  lookupUrl?: string;
}) {
  const intl = useIntl();
  return (
    <>
      {intl.formatMessage(messages.fieldCostCenterHelp)}
      {lookupUrl ? (
        <>
          {" "}
          <Button
            aria-label={intl.formatMessage(messages.costCenterLookupLinkLabel)}
            component="a"
            href={lookupUrl}
            icon={<ExternalLinkAltIcon />}
            iconPosition="end"
            isInline
            rel="noopener noreferrer"
            target="_blank"
            variant="link"
          >
            {intl.formatMessage(messages.costCenterLookupLink)}
          </Button>
        </>
      ) : null}
    </>
  );
}

function FieldHelp({
  error,
  help,
  id,
}: {
  error?: string;
  help: React.ReactNode;
  id: string;
}) {
  return (
    <FormHelperText>
      <HelperText>
        <HelperTextItem id={`${id}-help`}>{help}</HelperTextItem>
        {error ? (
          <HelperTextItem id={`${id}-error`} variant="error">
            {error}
          </HelperTextItem>
        ) : null}
      </HelperText>
    </FormHelperText>
  );
}

function describedBy(id: string, error: string | undefined): string {
  return error ? `${id}-error ${id}-help` : `${id}-help`;
}

function ErrorSummary({
  errors,
  idPrefix,
}: {
  errors: FieldErrors;
  idPrefix: string;
}) {
  const intl = useIntl();
  const invalid = fieldOrder.filter((field) => errors[field] !== undefined);
  if (invalid.length === 0) {
    return null;
  }
  return (
    <Alert
      isInline
      title={intl.formatMessage(messages.errorSummaryTitle, {
        count: invalid.length,
      })}
      variant="danger"
    >
      <List>
        {invalid.map((field) => (
          <ListItem key={field}>
            <a
              href={`#${fieldId(idPrefix, field)}`}
              onClick={(event) => {
                event.preventDefault();
                focusField(idPrefix, field);
              }}
            >
              {intl.formatMessage(messages.errorSummaryEntry, {
                error: errors[field],
                field: fieldLabel(intl, field),
              })}
            </a>
          </ListItem>
        ))}
      </List>
    </Alert>
  );
}

function AccountFormFields({
  costCenterLookupUrl,
  errors,
  idPrefix,
  onChange,
  values,
}: {
  costCenterLookupUrl?: string;
  errors: FieldErrors;
  idPrefix: string;
  onChange: (field: FieldName, value: string) => void;
  values: FormValues;
}) {
  const intl = useIntl();
  const nameId = fieldId(idPrefix, "name");
  const descriptionId = fieldId(idPrefix, "description");
  const costCenterId = fieldId(idPrefix, "costCenter");
  return (
    <>
      <FormGroup
        fieldId={nameId}
        isRequired
        label={intl.formatMessage(messages.fieldName)}
      >
        <TextInput
          aria-describedby={describedBy(nameId, errors.name)}
          id={nameId}
          isRequired
          onChange={(_event, value) => {
            onChange("name", value);
          }}
          validated={errors.name ? "error" : "default"}
          value={values.name}
        />
        <FieldHelp
          error={errors.name}
          help={intl.formatMessage(messages.fieldNameHelp)}
          id={nameId}
        />
      </FormGroup>
      <FormGroup
        fieldId={descriptionId}
        label={intl.formatMessage(messages.fieldDescription)}
      >
        <TextArea
          aria-describedby={describedBy(descriptionId, errors.description)}
          id={descriptionId}
          onChange={(_event, value) => {
            onChange("description", value);
          }}
          resizeOrientation="vertical"
          validated={errors.description ? "error" : "default"}
          value={values.description}
        />
        <FieldHelp
          error={errors.description}
          help={intl.formatMessage(messages.fieldDescriptionHelp)}
          id={descriptionId}
        />
      </FormGroup>
      <FormGroup
        fieldId={costCenterId}
        label={intl.formatMessage(messages.fieldCostCenter)}
      >
        <TextInput
          aria-describedby={describedBy(costCenterId, errors.costCenter)}
          id={costCenterId}
          onChange={(_event, value) => {
            onChange("costCenter", value);
          }}
          validated={errors.costCenter ? "error" : "default"}
          value={values.costCenter}
        />
        <FieldHelp
          error={errors.costCenter}
          help={
            <PlatformServiceAccountCostCenterHelp
              lookupUrl={costCenterLookupUrl}
            />
          }
          id={costCenterId}
        />
      </FormGroup>
    </>
  );
}

/** Form state shared by the create and edit modals (WEB-PSA-09, WEB-PSA-12). */
function useAccountForm(initialValues: FormValues) {
  const intl = useIntl();
  const idPrefix = useId();
  const [values, setValues] = useState(initialValues);
  const [errors, setErrors] = useState<FieldErrors>({});
  const [showSummary, setShowSummary] = useState(false);
  const [alert, setAlert] = useState<DialogAlert>();
  const change = (field: FieldName, value: string) => {
    setValues((current) => ({ ...current, [field]: value }));
    setErrors((current) => ({ ...current, [field]: undefined }));
  };
  /** Validates; on failure shows the summary and focuses the first field. */
  const validate = (): boolean => {
    const found = validateAccountForm(intl, values);
    setErrors(found);
    setAlert(undefined);
    const first = firstInvalidField(found);
    setShowSummary(first !== undefined);
    if (first) {
      focusField(idPrefix, first);
      return false;
    }
    return true;
  };
  const markField = (field: FieldName, message: string) => {
    setErrors((current) => ({ ...current, [field]: message }));
    focusField(idPrefix, field);
  };
  /** Maps `409` name exists and `400` onto fields; true when handled. */
  const mapFieldFailure = (error: unknown): boolean => {
    const failure = platformServiceAccountError(error);
    if (failure?.code === nameExistsCode) {
      markField("name", intl.formatMessage(messages.errorNameExists));
      return true;
    }
    if (failure?.kind === "invalid") {
      const reason =
        failure.reason ?? intl.formatMessage(messages.errorValidationTitle);
      const field = fieldForReason(reason);
      if (field) {
        markField(field, reason);
      } else {
        setAlert({
          body: reason,
          title: intl.formatMessage(messages.errorValidationTitle),
          variant: "danger",
        });
      }
      return true;
    }
    return false;
  };
  return {
    alert,
    change,
    errors,
    idPrefix,
    mapFieldFailure,
    setAlert,
    showSummary,
    validate,
    values,
  };
}

function CreateDialog({
  costCenterLookupUrl,
  onClose,
  onCreated,
}: {
  costCenterLookupUrl?: string;
  onClose: () => void;
  onCreated: (result: PlatformServiceAccountSecretResult) => void;
}) {
  const intl = useIntl();
  const create = useCreatePlatformServiceAccount();
  const form = useAccountForm(emptyValues);
  const titleId = useId();
  const descriptionId = useId();
  const [canRetry, setCanRetry] = useState(false);

  const submit = async () => {
    if (create.isPending || !form.validate()) {
      return;
    }
    const input: PlatformServiceAccountCreateInput = {
      name: form.values.name.trim(),
    };
    if (form.values.description !== "") {
      input.description = form.values.description;
    }
    if (form.values.costCenter !== "") {
      input.costCenter = form.values.costCenter;
    }
    try {
      const result = await create.execute(input);
      onCreated(result);
    } catch (error) {
      const failure = platformServiceAccountError(error);
      if (failure?.kind === "cancelled" || form.mapFieldFailure(error)) {
        return;
      }
      if (failure?.noResponse) {
        form.setAlert({
          body: intl.formatMessage(messages.createUnknownBody),
          title: intl.formatMessage(messages.createUnknownTitle),
          variant: "warning",
        });
        return;
      }
      const deniedOrGone = deniedOrGoneAlert(intl, error);
      if (deniedOrGone) {
        form.setAlert(deniedOrGone);
        return;
      }
      form.setAlert({
        body: intl.formatMessage(messages.createFailedBody),
        title: intl.formatMessage(messages.createFailedTitle),
        variant: "danger",
      });
      setCanRetry(true);
    }
  };

  return (
    <Modal
      aria-describedby={descriptionId}
      aria-labelledby={titleId}
      isOpen
      onClose={create.isPending ? undefined : onClose}
      variant={ModalVariant.medium}
    >
      <ModalHeader
        description={intl.formatMessage(messages.createDescription)}
        descriptorId={descriptionId}
        labelId={titleId}
        title={intl.formatMessage(messages.createTitle)}
      />
      <ModalBody>
        <Stack hasGutter>
          {form.showSummary ? (
            <StackItem>
              <ErrorSummary errors={form.errors} idPrefix={form.idPrefix} />
            </StackItem>
          ) : null}
          {form.alert ? (
            <StackItem>
              <DialogAlertView alert={form.alert} />
            </StackItem>
          ) : null}
          <StackItem>
            <Form
              id={`${form.idPrefix}-form`}
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                void submit();
              }}
            >
              <AccountFormFields
                costCenterLookupUrl={costCenterLookupUrl}
                errors={form.errors}
                idPrefix={form.idPrefix}
                onChange={form.change}
                values={form.values}
              />
            </Form>
          </StackItem>
          <StackItem>
            <Content component="p">
              {intl.formatMessage(messages.createCapabilities)}
            </Content>
          </StackItem>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          form={`${form.idPrefix}-form`}
          isDisabled={create.isPending}
          isLoading={create.isPending}
          spinnerAriaValueText={intl.formatMessage(messages.creating)}
          type="submit"
          variant="primary"
        >
          {intl.formatMessage(
            canRetry ? messages.retry : messages.createSubmit,
          )}
        </Button>
        <Button isDisabled={create.isPending} onClick={onClose} variant="link">
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

function EditDialog({
  account,
  costCenterLookupUrl,
  onClose,
}: {
  account: PlatformServiceAccount;
  costCenterLookupUrl?: string;
  onClose: () => void;
}) {
  const intl = useIntl();
  const toast = usePlatformServiceAccountToasts();
  const invalidate = useInvalidatePlatformServiceAccount();
  const update = useUpdatePlatformServiceAccount(account.id);
  const initialValues: FormValues = {
    costCenter: account.costCenter ?? "",
    description: account.description ?? "",
    name: account.name,
  };
  const form = useAccountForm(initialValues);
  const titleId = useId();

  const submit = () => {
    if (update.isPending || !form.validate()) {
      return;
    }
    const input: PlatformServiceAccountUpdateInput = {};
    const name = form.values.name.trim();
    if (name !== account.name) {
      input.name = name;
    }
    if (form.values.description !== initialValues.description) {
      input.description = form.values.description;
    }
    if (form.values.costCenter !== initialValues.costCenter) {
      input.costCenter = form.values.costCenter;
    }
    if (Object.keys(input).length === 0) {
      onClose();
      return;
    }
    update.mutate(input, {
      onError: (error) => {
        const failure = platformServiceAccountError(error);
        if (failure?.kind === "cancelled") {
          return;
        }
        if (failure?.code === nameExistsCode) {
          form.mapFieldFailure(error);
          form.setAlert({
            title: intl.formatMessage(messages.editNothingChanged),
            variant: "danger",
          });
          return;
        }
        if (form.mapFieldFailure(error)) {
          return;
        }
        const refusal = repositoryRefusalAlert(
          intl,
          error,
          invalidate,
          account,
        );
        if (refusal) {
          form.setAlert(refusal);
          return;
        }
        const unknown = unknownOutcomeAlert(
          intl,
          error,
          messages.editUnknownBody,
          invalidate,
          account.id,
        );
        if (unknown) {
          form.setAlert(unknown);
          return;
        }
        const deniedOrGone = deniedOrGoneAlert(intl, error);
        if (failure?.kind === "not-found") {
          void invalidate();
        }
        form.setAlert(
          deniedOrGone ?? {
            body: intl.formatMessage(messages.editFailedBody),
            title: intl.formatMessage(messages.editNothingChanged),
            variant: "danger",
          },
        );
      },
      onSuccess: (updated) => {
        toast({
          title: intl.formatMessage(messages.editedToast, {
            name: updated.name,
          }),
          variant: "success",
        });
        onClose();
      },
    });
  };

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={update.isPending ? undefined : onClose}
      variant={ModalVariant.medium}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.editTitle, { name: account.name })}
      />
      <ModalBody>
        <Stack hasGutter>
          {form.showSummary ? (
            <StackItem>
              <ErrorSummary errors={form.errors} idPrefix={form.idPrefix} />
            </StackItem>
          ) : null}
          {form.alert ? (
            <StackItem>
              <DialogAlertView alert={form.alert} />
            </StackItem>
          ) : null}
          <StackItem>
            <Alert
              isInline
              isPlain
              title={intl.formatMessage(messages.editCostCenterInfo)}
              variant="info"
            />
          </StackItem>
          <StackItem>
            <Form
              id={`${form.idPrefix}-form`}
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                submit();
              }}
            >
              <AccountFormFields
                costCenterLookupUrl={costCenterLookupUrl}
                errors={form.errors}
                idPrefix={form.idPrefix}
                onChange={form.change}
                values={form.values}
              />
            </Form>
          </StackItem>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          form={`${form.idPrefix}-form`}
          isDisabled={update.isPending}
          isLoading={update.isPending}
          spinnerAriaValueText={intl.formatMessage(messages.saving)}
          type="submit"
          variant="primary"
        >
          {intl.formatMessage(messages.editSave)}
        </Button>
        <Button isDisabled={update.isPending} onClick={onClose} variant="link">
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/**
 * The one-time secret handoff (WEB-PSA-11). The secret lives only in the
 * `result` prop held by the dialogs' local state and is discarded on Done.
 */
function SecretDialog({
  onDone,
  result,
  variant,
}: {
  onDone: () => void;
  result: PlatformServiceAccountSecretResult;
  variant: "create" | "regenerate";
}) {
  const intl = useIntl();
  const titleId = useId();
  const [apiUrl, setApiUrl] = useState(defaultApiUrl);
  const [isLoginExpanded, setIsLoginExpanded] = useState(true);
  const [isCiExpanded, setIsCiExpanded] = useState(false);
  const name = result.account.name;
  const clientId = shellArgument(result.credential.clientId);
  const loginCommand = (url: string) =>
    buildPlatformServiceAccountLoginCommand(url, result.credential.clientId);
  const ciCommands = (url: string) =>
    [
      `export HSCTL_URL=${url}`,
      `export HSCTL_CLIENT_ID=${clientId}`,
      'export HSCTL_CLIENT_SECRET="$CI_SECRET_STORE_VALUE"',
      "hsctl list gateways",
    ].join("\n");
  const apiUrlLabels = {
    [apiUrlMarker]: intl.formatMessage(messages.apiUrlField),
  };
  const apiUrlValues = { [apiUrlMarker]: apiUrl };
  const changeApiUrl = (_marker: string, value: string) => {
    setApiUrl(value);
  };

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={onDone}
      variant={ModalVariant.large}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(
          variant === "create"
            ? messages.secretTitleCreated
            : messages.secretTitleRegenerated,
          { name },
        )}
      />
      <ModalBody>
        <Stack hasGutter>
          <StackItem>
            <Alert
              isInline
              title={intl.formatMessage(messages.secretAlertTitle)}
              variant="info"
            >
              <p>{intl.formatMessage(messages.secretAlertBody)}</p>
              {variant === "regenerate" ? (
                <p>{intl.formatMessage(messages.secretAlertRegenerated)}</p>
              ) : null}
            </Alert>
          </StackItem>
          <StackItem>
            <Title headingLevel="h3" size="md">
              {intl.formatMessage(messages.clientId)}
            </Title>
            {/* Identifier copy: the copy control and the value name the
                account (WEB-PSA-11.05). */}
            <ClipboardCopy
              clickTip={intl.formatMessage(messages.copied)}
              copyAriaLabel={intl.formatMessage(messages.copyClientId, {
                name,
              })}
              hoverTip={intl.formatMessage(messages.copyClientId, { name })}
              isReadOnly
              textAriaLabel={intl.formatMessage(messages.clientIdFor, {
                name,
              })}
            >
              {result.credential.clientId}
            </ClipboardCopy>
          </StackItem>
          <StackItem>
            <Title headingLevel="h3" size="md">
              {intl.formatMessage(messages.clientSecret)}
            </Title>
            <SecretValueField secret={result.credential.clientSecret} />
          </StackItem>
          <StackItem>
            <ExpandableSection
              isExpanded={isLoginExpanded}
              onToggle={(_event, expanded) => {
                setIsLoginExpanded(expanded);
              }}
              toggleText={intl.formatMessage(messages.loginSection)}
            >
              <Stack hasGutter>
                <StackItem>
                  <Content component="p">
                    {intl.formatMessage(messages.loginSteps)}
                  </Content>
                </StackItem>
                <StackItem>
                  <CommandBlock
                    copyAriaLabel={intl.formatMessage(messages.loginCopy)}
                    copyText={loginCommand(apiUrl)}
                    labels={apiUrlLabels}
                    markers={apiUrlMarkers}
                    onFieldChange={changeApiUrl}
                    templateCommand={loginCommand(apiUrlMarker)}
                    values={apiUrlValues}
                  />
                </StackItem>
              </Stack>
            </ExpandableSection>
          </StackItem>
          <StackItem>
            <ExpandableSection
              isExpanded={isCiExpanded}
              onToggle={(_event, expanded) => {
                setIsCiExpanded(expanded);
              }}
              toggleText={intl.formatMessage(messages.ciSection)}
            >
              <Stack hasGutter>
                <StackItem>
                  <Content component="p">
                    {intl.formatMessage(messages.ciSteps)}
                  </Content>
                </StackItem>
                <StackItem>
                  <CommandBlock
                    copyAriaLabel={intl.formatMessage(messages.ciCopy)}
                    copyText={ciCommands(apiUrl)}
                    labels={apiUrlLabels}
                    markers={apiUrlMarkers}
                    onFieldChange={changeApiUrl}
                    templateCommand={ciCommands(apiUrlMarker)}
                    values={apiUrlValues}
                  />
                </StackItem>
              </Stack>
            </ExpandableSection>
          </StackItem>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button onClick={onDone} variant="primary">
          {intl.formatMessage(messages.done)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

function RegenerateDialog({
  account,
  onClose,
  onRegenerated,
}: {
  account: PlatformServiceAccount;
  onClose: () => void;
  onRegenerated: (result: PlatformServiceAccountSecretResult) => void;
}) {
  const intl = useIntl();
  const regenerate = useRegeneratePlatformServiceAccountSecret();
  const invalidate = useInvalidatePlatformServiceAccount();
  const titleId = useId();
  const [alert, setAlert] = useState<DialogAlert>();
  const [canRetry, setCanRetry] = useState(false);

  const confirm = async () => {
    setAlert(undefined);
    try {
      onRegenerated(await regenerate.execute(account.id));
    } catch (error) {
      const failure = platformServiceAccountError(error);
      if (failure?.kind === "cancelled") {
        return;
      }
      const unknown = unknownOutcomeAlert(
        intl,
        error,
        messages.regenerateUnknownBody,
        invalidate,
        account.id,
      );
      if (unknown) {
        setAlert(unknown);
        return;
      }
      const refusal = repositoryRefusalAlert(intl, error, invalidate, account);
      if (refusal) {
        setAlert(refusal);
        return;
      }
      if (failure?.code === notMutableCode) {
        setAlert({
          title: intl.formatMessage(messages.regenerateNotMutable),
          variant: "danger",
        });
        void invalidate(account.id);
        return;
      }
      const deniedOrGone = deniedOrGoneAlert(intl, error);
      if (deniedOrGone) {
        setAlert(deniedOrGone);
        if (failure?.kind === "not-found") {
          void invalidate();
        }
        return;
      }
      setAlert({
        body: intl.formatMessage(messages.regenerateFailedBody),
        title: intl.formatMessage(messages.regenerateFailedTitle),
        variant: "danger",
      });
      setCanRetry(true);
    }
  };

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={regenerate.isPending ? undefined : onClose}
      variant={ModalVariant.small}
    >
      <AlertModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.regenerateTitle, {
          name: account.name,
        })}
      />
      <ModalBody>
        <Stack hasGutter>
          <StackItem>
            <List>
              <ListItem>
                {intl.formatMessage(messages.regenerateStops)}
              </ListItem>
              <ListItem>
                {intl.formatMessage(messages.regenerateFails)}
              </ListItem>
              <ListItem>
                {intl.formatMessage(messages.regenerateUnchanged)}
              </ListItem>
            </List>
          </StackItem>
          {alert ? (
            <StackItem>
              <DialogAlertView alert={alert} />
            </StackItem>
          ) : null}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          isDisabled={regenerate.isPending}
          isLoading={regenerate.isPending}
          onClick={() => {
            void confirm();
          }}
          spinnerAriaValueText={intl.formatMessage(messages.regenerating)}
          variant="danger"
        >
          {intl.formatMessage(
            canRetry ? messages.retry : messages.regenerateConfirm,
          )}
        </Button>
        <Button
          isDisabled={regenerate.isPending}
          onClick={onClose}
          variant="link"
        >
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/** Maps a failed disable or enable to its message (WEB-PSA-14). */
function stateChangeFailure(
  intl: IntlShape,
  error: unknown,
  invalidate: (accountId?: string) => Promise<void>,
  accountId: string,
): DialogAlert | undefined {
  const failure = platformServiceAccountError(error);
  if (failure?.kind === "cancelled") {
    return undefined;
  }
  const unknown = unknownOutcomeAlert(
    intl,
    error,
    messages.changeUnknownBody,
    invalidate,
    accountId,
  );
  if (unknown) {
    return unknown;
  }
  if (failure?.code === notMutableCode) {
    void invalidate(accountId);
    return {
      title: intl.formatMessage(messages.changeNotMutable),
      variant: "danger",
    };
  }
  if (failure?.kind === "not-found") {
    void invalidate();
  }
  return (
    deniedOrGoneAlert(intl, error) ?? {
      body: intl.formatMessage(messages.changeFailedBody),
      title: intl.formatMessage(messages.changeFailedTitle),
      variant: "danger",
    }
  );
}

function DisableDialog({
  account,
  onClose,
}: {
  account: PlatformServiceAccount;
  onClose: () => void;
}) {
  const intl = useIntl();
  const toast = usePlatformServiceAccountToasts();
  const invalidate = useInvalidatePlatformServiceAccount();
  const disable = useTogglePlatformServiceAccount("disable");
  const titleId = useId();
  const [alert, setAlert] = useState<DialogAlert>();

  const confirm = () => {
    setAlert(undefined);
    disable.mutate(account, {
      onError: (error) => {
        setAlert(stateChangeFailure(intl, error, invalidate, account.id));
      },
      onSuccess: ({ outcome }) => {
        toast(
          outcome === "accepted"
            ? {
                body: intl.formatMessage(messages.changeAcceptedBody),
                title: intl.formatMessage(messages.disableAcceptedTitle, {
                  name: account.name,
                }),
                variant: "info",
              }
            : {
                body: intl.formatMessage(messages.disabledToastBody),
                title: intl.formatMessage(messages.disabledToastTitle, {
                  name: account.name,
                }),
                variant: "success",
              },
        );
        onClose();
      },
    });
  };

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={disable.isPending ? undefined : onClose}
      variant={ModalVariant.small}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.disableTitle, {
          name: account.name,
        })}
      />
      <ModalBody>
        <Stack hasGutter>
          <StackItem>
            <Content component="p">
              {intl.formatMessage(
                isRepositoryManagedPlatformServiceAccount(account)
                  ? messages.disableRepositoryBody
                  : messages.disableBody,
              )}
            </Content>
          </StackItem>
          {alert ? (
            <StackItem>
              <DialogAlertView alert={alert} />
            </StackItem>
          ) : null}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          isDisabled={disable.isPending}
          isLoading={disable.isPending}
          onClick={confirm}
          spinnerAriaValueText={intl.formatMessage(messages.disabling)}
          variant="primary"
        >
          {intl.formatMessage(messages.disableConfirm)}
        </Button>
        <Button isDisabled={disable.isPending} onClick={onClose} variant="link">
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/** Enable runs without a confirmation and reports through toasts (WEB-PSA-14). */
export function useEnablePlatformServiceAccount() {
  const intl = useIntl();
  const toast = usePlatformServiceAccountToasts();
  const invalidate = useInvalidatePlatformServiceAccount();
  const mutation = useTogglePlatformServiceAccount("enable");
  const enable = (account: PlatformServiceAccount) => {
    // `mutateAsync` settles each call on its own promise. Callbacks passed to
    // `mutate` run only for the latest call, so enabling two rows quickly
    // would drop the first result (WEB-PSA-14).
    void mutation.mutateAsync(account).then(
      ({ outcome }) => {
        toast(
          outcome === "accepted"
            ? {
                body: intl.formatMessage(messages.changeAcceptedBody),
                title: intl.formatMessage(messages.enableAcceptedTitle, {
                  name: account.name,
                }),
                variant: "info",
              }
            : {
                body: intl.formatMessage(
                  isRepositoryManagedPlatformServiceAccount(account)
                    ? messages.enabledRepositoryToastBody
                    : messages.enabledToastBody,
                ),
                title: intl.formatMessage(messages.enabledToastTitle, {
                  name: account.name,
                }),
                variant: "success",
              },
        );
      },
      (error: unknown) => {
        const alert = stateChangeFailure(intl, error, invalidate, account.id);
        if (alert) {
          toast({
            body: alert.body ?? alert.title,
            title: intl.formatMessage(messages.enableFailedTitle, {
              name: account.name,
            }),
            variant: "danger",
          });
        }
      },
    );
  };
  return { enable, isPending: mutation.isPending };
}

interface GatewayRow {
  id: string;
  name: string;
  role: PlatformServiceAccountGatewayRole;
}

function GatewayTable({
  accountName,
  rows,
}: {
  accountName: string;
  rows: readonly GatewayRow[];
}) {
  const intl = useIntl();
  if (rows.length === 0) {
    return null;
  }
  const gatewayHeading = intl.formatMessage(messages.columnGateway);
  const roleHeading = intl.formatMessage(messages.columnRole);
  return (
    <Table
      aria-label={intl.formatMessage(messages.gatewaysTableLabel, {
        name: accountName,
      })}
      variant="compact"
    >
      <Thead>
        <Tr>
          <Th>{gatewayHeading}</Th>
          <Th>{roleHeading}</Th>
        </Tr>
      </Thead>
      <Tbody>
        {rows.map((row) => (
          <Tr key={row.id}>
            <Td dataLabel={gatewayHeading}>{row.name}</Td>
            <Td dataLabel={roleHeading}>{gatewayRoleLabel(intl, row.role)}</Td>
          </Tr>
        ))}
      </Tbody>
    </Table>
  );
}

interface GatewaySummary {
  hiddenCount: number;
  rows: readonly GatewayRow[];
  /** Visible gateways that match, listed or not. */
  total: number;
}

function GatewayCounts({
  accountId,
  accountName,
  detailHref,
  summary,
}: {
  accountId: string;
  accountName: string;
  detailHref: (accountId: string) => string;
  summary: GatewaySummary;
}) {
  const intl = useIntl();
  const more = summary.total - summary.rows.length;
  return (
    <>
      {more > 0 ? (
        <StackItem>
          <Content component="p">
            {intl.formatMessage(messages.moreVisibleGateways, {
              count: more,
            })}
          </Content>
          <Content component="p">
            <Link to={`${detailHref(accountId)}?tab=gateways`}>
              {intl.formatMessage(messages.viewGatewaysTab, {
                name: accountName,
              })}
            </Link>
          </Content>
        </StackItem>
      ) : null}
      {summary.hiddenCount > 0 ? (
        <StackItem>
          <Content component="p">
            {intl.formatMessage(messages.hiddenGateways, {
              count: summary.hiddenCount,
            })}
          </Content>
        </StackItem>
      ) : null}
    </>
  );
}

function toRows(
  items: readonly PlatformServiceAccountGateway[] | undefined,
): GatewayRow[] {
  return (items ?? []).map(({ id, name, role }) => ({ id, name, role }));
}

function DeleteDialog({
  account,
  detailHref,
  onClose,
  onDeleted,
}: {
  account: PlatformServiceAccount;
  detailHref: (accountId: string) => string;
  onClose: (reason?: PlatformServiceAccountDialogCloseReason) => void;
  onDeleted?: (
    account: PlatformServiceAccount,
    outcome: PlatformServiceAccountDeleteOutcome,
  ) => Promise<void> | void;
}) {
  const intl = useIntl();
  const toast = usePlatformServiceAccountToasts();
  const invalidate = useInvalidatePlatformServiceAccount();
  const checks = usePlatformServiceAccountDeleteChecks(account.id);
  const deletion = useDeletePlatformServiceAccount(account.id);
  const forget = useForgetPlatformServiceAccount();
  const titleId = useId();
  const [alert, setAlert] = useState<DialogAlert>();
  const [canRetry, setCanRetry] = useState(false);
  const [refusal, setRefusal] =
    useState<PlatformServiceAccountSoleOwnerRefusal>();
  const name = account.name;

  const confirm = async () => {
    setAlert(undefined);
    let outcome: PlatformServiceAccountDeleteOutcome;
    try {
      outcome = await deletion.mutateAsync();
    } catch (error) {
      const failure = platformServiceAccountError(error);
      if (failure?.kind === "cancelled") {
        return;
      }
      if (failure?.soleOwnerRefusal) {
        setRefusal(failure.soleOwnerRefusal);
        return;
      }
      if (failure?.noResponse) {
        // The account may be gone; refresh the list without refetching the
        // detail queries, which would swap this dialog's view.
        void forget(account.id);
        setAlert({
          body: intl.formatMessage(messages.deleteUnknownBody),
          title: intl.formatMessage(messages.unknownOutcomeTitle),
          variant: "warning",
        });
        return;
      }
      const repositoryRefusal = repositoryRefusalAlert(
        intl,
        error,
        invalidate,
        account,
      );
      if (repositoryRefusal) {
        setAlert(repositoryRefusal);
        return;
      }
      if (failure?.kind === "not-found") {
        void invalidate();
      }
      const deniedOrGone = deniedOrGoneAlert(intl, error);
      if (deniedOrGone) {
        setAlert(deniedOrGone);
        return;
      }
      setAlert({
        body: intl.formatMessage(messages.deleteFailedBody),
        title: intl.formatMessage(messages.deleteFailedTitle),
        variant: "danger",
      });
      setCanRetry(true);
      return;
    }
    // Report the outcome (the detail page navigates away) before settling the
    // cache: refetching the account's detail queries now would fail with
    // `404` and unmount the page and this dialog first (WEB-PSA-15).
    if (onDeleted) {
      await onDeleted(account, outcome);
    } else {
      toast(
        outcome === "accepted"
          ? {
              body: intl.formatMessage(messages.deleteAcceptedBody),
              title: intl.formatMessage(messages.deleteAcceptedTitle, {
                name,
              }),
              variant: "info",
            }
          : {
              body: intl.formatMessage(messages.deletedToastBody),
              title: intl.formatMessage(messages.deletedToastTitle, {
                name,
              }),
              variant: "success",
            },
      );
    }
    onClose("deleted");
    void forget(account.id);
  };

  const closeBlocked = () => {
    onClose();
  };
  const close = deletion.isPending ? undefined : closeBlocked;
  const cancelButton = (
    <Button isDisabled={deletion.isPending} onClick={close} variant="link">
      {intl.formatMessage(messages.cancel)}
    </Button>
  );

  let blocked: GatewaySummary | undefined;
  if (refusal) {
    const known = new Map(
      [
        ...toRows(checks.soleOwner.data?.items),
        ...toRows(checks.gateways.data?.items),
      ].map((row) => [row.id, row.name]),
    );
    blocked = {
      hiddenCount: refusal.hiddenCount,
      rows: refusal.gatewayIds.map((id) => ({
        id,
        name: known.get(id) ?? id,
        role: "owner",
      })),
      total: refusal.gatewayIds.length,
    };
  } else if (checks.isSoleOwner && checks.soleOwner.data) {
    blocked = {
      hiddenCount: checks.soleOwner.data.hiddenCount,
      rows: toRows(checks.soleOwner.data.items),
      total: checks.soleOwner.data.total,
    };
  }

  if (blocked) {
    return (
      <Modal
        aria-labelledby={titleId}
        isOpen
        onClose={closeBlocked}
        variant={ModalVariant.medium}
      >
        <AlertModalHeader
          labelId={titleId}
          title={intl.formatMessage(messages.blockedTitle, { name })}
        />
        <ModalBody>
          <Stack hasGutter>
            <StackItem>
              <Content component="p">
                {intl.formatMessage(messages.blockedBody, {
                  count: blocked.total + blocked.hiddenCount,
                  name,
                })}
              </Content>
            </StackItem>
            <StackItem>
              <GatewayTable accountName={name} rows={blocked.rows} />
            </StackItem>
            <GatewayCounts
              accountId={account.id}
              accountName={name}
              detailHref={detailHref}
              summary={blocked}
            />
            <StackItem>
              <Content component="p">
                {intl.formatMessage(messages.blockedGuidance)}
              </Content>
            </StackItem>
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button onClick={closeBlocked} variant="primary">
            {intl.formatMessage(messages.close)}
          </Button>
        </ModalFooter>
      </Modal>
    );
  }

  const failedCheck = checks.soleOwner.isError
    ? checks.soleOwner
    : checks.gateways.isError
      ? checks.gateways
      : undefined;
  // The gateways check runs only after the sole-owner check succeeds, so a
  // disabled (pending) gateways query alone does not mean a check is running.
  const isChecking =
    checks.soleOwner.isFetching ||
    checks.soleOwner.isPending ||
    checks.gateways.isFetching ||
    (checks.soleOwner.isSuccess &&
      !checks.isSoleOwner &&
      checks.gateways.isPending);

  if (failedCheck || isChecking || !checks.gateways.data) {
    return (
      <Modal
        aria-labelledby={titleId}
        isOpen
        onClose={close}
        variant={ModalVariant.small}
      >
        <AlertModalHeader
          labelId={titleId}
          title={intl.formatMessage(messages.deleteTitle, { name })}
        />
        <ModalBody>
          {failedCheck && !isChecking ? (
            <Alert
              actionLinks={
                <Button
                  isInline
                  onClick={() => {
                    void failedCheck.refetch();
                  }}
                  variant="link"
                >
                  {intl.formatMessage(messages.retry)}
                </Button>
              }
              isInline
              title={intl.formatMessage(messages.deleteCheckFailedTitle)}
              variant="danger"
            >
              {intl.formatMessage(messages.deleteCheckFailedBody)}
            </Alert>
          ) : (
            <Spinner aria-label={intl.formatMessage(messages.deleteChecking)} />
          )}
        </ModalBody>
        <ModalFooter>{cancelButton}</ModalFooter>
      </Modal>
    );
  }

  const access: GatewaySummary = {
    hiddenCount: checks.gateways.data.hiddenCount,
    rows: toRows(checks.gateways.data.items),
    total: checks.gateways.data.total,
  };
  const accessCount = access.total + access.hiddenCount;

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={close}
      variant={accessCount > 0 ? ModalVariant.medium : ModalVariant.small}
    >
      <AlertModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.deleteTitle, { name })}
      />
      <ModalBody>
        <Stack hasGutter>
          <StackItem>
            <Content component="p">
              {intl.formatMessage(messages.deletePermanent, { name })}
            </Content>
          </StackItem>
          {accessCount > 0 ? (
            <>
              <StackItem>
                <Alert
                  isInline
                  title={intl.formatMessage(messages.deleteAccessTitle, {
                    count: accessCount,
                    name,
                  })}
                  variant="warning"
                >
                  {intl.formatMessage(messages.deleteAccessBody)}
                </Alert>
              </StackItem>
              <StackItem>
                <GatewayTable accountName={name} rows={access.rows} />
              </StackItem>
              <GatewayCounts
                accountId={account.id}
                accountName={name}
                detailHref={detailHref}
                summary={access}
              />
            </>
          ) : null}
          {alert ? (
            <StackItem>
              <DialogAlertView alert={alert} />
            </StackItem>
          ) : null}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          isDisabled={deletion.isPending}
          isLoading={deletion.isPending}
          onClick={() => {
            void confirm();
          }}
          spinnerAriaValueText={intl.formatMessage(messages.deleting)}
          variant="danger"
        >
          {intl.formatMessage(
            canRetry ? messages.retry : messages.deleteConfirm,
          )}
        </Button>
        {cancelButton}
      </ModalFooter>
    </Modal>
  );
}

/**
 * Every platform service account dialog (WEB-PSA-09 to WEB-PSA-15), driven by
 * a request from the collection page or the detail page. A create or
 * regenerate that succeeds continues into the one-time secret dialog.
 */
export function PlatformServiceAccountDialogs({
  costCenterLookupUrl,
  detailHref = defaultDetailHref,
  onClose,
  onDeleted,
  request,
}: {
  costCenterLookupUrl?: string;
  /** Detail page path of an account; used for the Gateways tab link. */
  detailHref?: (accountId: string) => string;
  onClose: (reason?: PlatformServiceAccountDialogCloseReason) => void;
  onDeleted?: (
    account: PlatformServiceAccount,
    outcome: PlatformServiceAccountDeleteOutcome,
  ) => Promise<void> | void;
  request: PlatformServiceAccountDialogRequest | undefined;
}): React.ReactNode {
  const [secret, setSecret] = useState<{
    result: PlatformServiceAccountSecretResult;
    variant: "create" | "regenerate";
  }>();

  if (secret) {
    return (
      <SecretDialog
        onDone={() => {
          setSecret(undefined);
          onClose();
        }}
        result={secret.result}
        variant={secret.variant}
      />
    );
  }
  if (!request) {
    return null;
  }
  switch (request.kind) {
    case "create":
      return (
        <CreateDialog
          costCenterLookupUrl={costCenterLookupUrl}
          onClose={onClose}
          onCreated={(result) => {
            setSecret({ result, variant: "create" });
          }}
        />
      );
    case "edit":
      return (
        <EditDialog
          account={request.account}
          costCenterLookupUrl={costCenterLookupUrl}
          key={request.account.id}
          onClose={onClose}
        />
      );
    case "regenerate":
      return (
        <RegenerateDialog
          account={request.account}
          key={request.account.id}
          onClose={onClose}
          onRegenerated={(result) => {
            setSecret({ result, variant: "regenerate" });
          }}
        />
      );
    case "disable":
      return (
        <DisableDialog
          account={request.account}
          key={request.account.id}
          onClose={onClose}
        />
      );
    case "delete":
      return (
        <DeleteDialog
          account={request.account}
          detailHref={detailHref}
          key={request.account.id}
          onClose={onClose}
          onDeleted={onDeleted}
        />
      );
  }
}
