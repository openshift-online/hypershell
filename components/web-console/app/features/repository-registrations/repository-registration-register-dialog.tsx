import {
  Alert,
  Button,
  Content,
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
  Stack,
  StackItem,
  TextInput,
} from "@patternfly/react-core";
import { useEffect, useId, useRef, useState } from "react";
import { useIntl, type IntlShape } from "react-intl";
import { Link } from "react-router";

import {
  repositoryRegistrationCreateRequest,
  type RepositoryRegistrationFormValues,
} from "../../application/repository-registrations/repository-registration-form";
import type {
  RepositoryRegistration,
  RepositoryRegistrationReference,
} from "../../application/repository-registrations/repository-registration-types";
import { routePaths } from "../../../shared/routes";
import { repositoryRegistrationError } from "./repository-registration-errors";
import { repositoryRegisterMessages as messages } from "./repository-registration-register-messages";
import {
  useInvalidateRepositoryRegistrationLists,
  useRegisterRepository,
  useRepositoryRegistrationOperations,
} from "./use-repository-registrations";

/** Field IDs; only one register form is open at a time. */
const urlFieldId = "repository-register-url";
const nameFieldId = "repository-register-name";
const formId = "repository-register-form";

/** API error codes of the register request (WEB-REPO-13). */
const notPublicCode = "repository_not_public";
const notCanonicalCode = "repository_url_not_canonical";
const hostNotSupportedCode = "repository_host_not_supported";
const invalidUrlCode = "invalid_url";
const conflictCode = "repository_url_conflict";
const pendingLimitCode = "repository_pending_limit";
const forgeUnavailableCode = "forge_unavailable";

/** The error shown on the URL field (WEB-REPO-12, WEB-REPO-13). */
export type RepositoryRegisterUrlError =
  | { canonicalUrl?: string; kind: "not-canonical" }
  | { kind: "host" | "invalid" | "invalid-refused" | "not-public" };

/** The form alert above the fields (WEB-REPO-13). */
export type RepositoryRegisterAlert =
  | { kind: "conflict"; reference: RepositoryRegistrationReference | null }
  | { kind: "denied" | "failed" | "forge" | "no-response" | "pending-limit" }
  | { kind: "refused"; reason: string };

/** What the form shows after a failed register request (WEB-REPO-13). */
export type RepositoryRegisterOutcome =
  | { alert: RepositoryRegisterAlert; canRetry: boolean; kind: "alert" }
  | { conflictUrl?: string; kind: "conflict" }
  | { kind: "none" }
  | { kind: "url"; urlError: RepositoryRegisterUrlError };

const emptyValues: RepositoryRegistrationFormValues = { name: "", url: "" };

function focusField(id: string): void {
  document.getElementById(id)?.focus();
}

function urlErrorText(
  intl: IntlShape,
  error: RepositoryRegisterUrlError,
): string {
  switch (error.kind) {
    case "host":
      return intl.formatMessage(messages.hostNotSupported);
    case "invalid":
      return intl.formatMessage(messages.urlInvalid);
    case "invalid-refused":
      return intl.formatMessage(messages.urlInvalidRefused);
    case "not-canonical":
      return error.canonicalUrl === undefined
        ? intl.formatMessage(messages.notCanonicalWithoutUrl)
        : intl.formatMessage(messages.notCanonical, {
            url: error.canonicalUrl,
          });
    case "not-public":
      return intl.formatMessage(messages.notPublic);
  }
}

/**
 * The form outcome of a failed register request (WEB-REPO-13): an error on
 * the URL field, or a form alert. A conflict alert waits for the lookup of
 * the conflicting registration, so it is resolved by the caller.
 */
export function repositoryRegisterFailure(
  error: unknown,
): RepositoryRegisterOutcome {
  const failure = repositoryRegistrationError(error);
  if (failure?.kind === "cancelled") {
    return { kind: "none" };
  }
  if (failure === undefined) {
    return { alert: { kind: "failed" }, canRetry: true, kind: "alert" };
  }
  if (failure.noResponse) {
    return { alert: { kind: "no-response" }, canRetry: false, kind: "alert" };
  }
  switch (failure.kind) {
    case "invalid":
      switch (failure.code) {
        case notPublicCode:
          return { kind: "url", urlError: { kind: "not-public" } };
        case notCanonicalCode:
          return {
            kind: "url",
            urlError:
              failure.canonicalUrl === undefined
                ? { kind: "not-canonical" }
                : {
                    canonicalUrl: failure.canonicalUrl,
                    kind: "not-canonical",
                  },
          };
        case hostNotSupportedCode:
          return { kind: "url", urlError: { kind: "host" } };
        case invalidUrlCode:
          return { kind: "url", urlError: { kind: "invalid-refused" } };
        default:
          return {
            alert: { kind: "refused", reason: failure.reason ?? "" },
            canRetry: false,
            kind: "alert",
          };
      }
    case "conflicted":
      if (failure.code === conflictCode) {
        return failure.conflictUrl === undefined
          ? { kind: "conflict" }
          : { conflictUrl: failure.conflictUrl, kind: "conflict" };
      }
      break;
    case "rate-limited":
      if (failure.code === pendingLimitCode) {
        return {
          alert: { kind: "pending-limit" },
          canRetry: false,
          kind: "alert",
        };
      }
      break;
    case "unavailable":
      if (failure.statusCode === 503 && failure.code === forgeUnavailableCode) {
        return { alert: { kind: "forge" }, canRetry: true, kind: "alert" };
      }
      break;
    case "denied":
      return { alert: { kind: "denied" }, canRetry: false, kind: "alert" };
    default:
      break;
  }
  if (failure.reason !== undefined && (failure.statusCode ?? 500) < 500) {
    return {
      alert: { kind: "refused", reason: failure.reason },
      canRetry: false,
      kind: "alert",
    };
  }
  return { alert: { kind: "failed" }, canRetry: true, kind: "alert" };
}

function FormAlert({
  alert,
  detailHref,
  onLeave,
}: Readonly<{
  alert: RepositoryRegisterAlert;
  detailHref: (id: string) => string;
  onLeave: () => void;
}>) {
  const intl = useIntl();
  const link = (to: string, text: string) => (
    <Link onClick={onLeave} to={to}>
      {text}
    </Link>
  );
  const view = (
    variant: "danger" | "warning",
    title: string,
    body: string,
    action?: React.ReactNode,
  ) => (
    <Alert isInline isLiveRegion title={title} variant={variant}>
      {body === "" ? null : <Content component="p">{body}</Content>}
      {action ? <Content component="p">{action}</Content> : null}
    </Alert>
  );
  switch (alert.kind) {
    case "refused":
      return view(
        "danger",
        intl.formatMessage(messages.refusedTitle),
        alert.reason,
      );
    case "conflict":
      return view(
        "danger",
        intl.formatMessage(messages.conflictTitle),
        // The 409 names nothing of the existing registration, and the lookup
        // finds it only when it is visible to the user (PLAT-DATA-41).
        intl.formatMessage(
          alert.reference === null
            ? messages.conflictNotVisibleBody
            : messages.conflictBody,
        ),
        alert.reference === null
          ? link(
              `${routePaths.repositories}?state=Verified`,
              intl.formatMessage(messages.conflictFallbackLink),
            )
          : link(detailHref(alert.reference.id), alert.reference.name),
      );
    case "pending-limit":
      return view(
        "danger",
        intl.formatMessage(messages.pendingLimitTitle),
        intl.formatMessage(messages.pendingLimitBody),
        link(
          `${routePaths.repositories}?state=Pending`,
          intl.formatMessage(messages.pendingLimitLink),
        ),
      );
    case "forge":
      return view(
        "danger",
        intl.formatMessage(messages.forgeUnavailableTitle),
        intl.formatMessage(messages.forgeUnavailableBody),
      );
    case "denied":
      return view(
        "danger",
        intl.formatMessage(messages.deniedTitle),
        intl.formatMessage(messages.deniedBody),
      );
    case "failed":
      return view(
        "danger",
        intl.formatMessage(messages.failedTitle),
        intl.formatMessage(messages.failedBody),
      );
    case "no-response":
      return view(
        "warning",
        intl.formatMessage(messages.noResponseTitle),
        intl.formatMessage(messages.noResponseBody),
        link(
          routePaths.repositories,
          intl.formatMessage(messages.noResponseLink),
        ),
      );
  }
}

export interface RepositoryRegisterDialogProps {
  detailHref: (id: string) => string;
  /** Closes the form without a registration. */
  onClose: () => void;
  /** Called with the registration that a `201` created. */
  onRegistered: (repository: RepositoryRegistration) => void;
}

/**
 * The register form (WEB-REPO-12) and its result handling (WEB-REPO-13): a
 * medium modal with the URL and Name fields. The URL is validated and
 * normalized in the application core before the request; the API server
 * stays the authority. Every entry is kept after a failure.
 */
export function RepositoryRegisterDialog({
  detailHref,
  onClose,
  onRegistered,
}: RepositoryRegisterDialogProps) {
  const intl = useIntl();
  const operations = useRepositoryRegistrationOperations();
  const register = useRegisterRepository();
  const invalidateLists = useInvalidateRepositoryRegistrationLists();
  const titleId = useId();
  const descriptionId = useId();
  const [values, setValues] = useState(emptyValues);
  const [urlError, setUrlError] = useState<RepositoryRegisterUrlError>();
  const [showSummary, setShowSummary] = useState(false);
  const [alert, setAlert] = useState<RepositoryRegisterAlert>();
  const [canRetry, setCanRetry] = useState(false);
  const [isLookingUp, setIsLookingUp] = useState(false);
  const lookupRef = useRef<AbortController | null>(null);
  const isMountedRef = useRef(false);
  const isBusy = register.isPending || isLookingUp;

  // Cancels a running lookup of the conflicting registration when the form
  // goes away, and stops a late result from moving the user.
  useEffect(() => {
    isMountedRef.current = true;
    return () => {
      isMountedRef.current = false;
      lookupRef.current?.abort();
    };
  }, []);

  const markUrl = (error: RepositoryRegisterUrlError) => {
    setUrlError(error);
    focusField(urlFieldId);
  };

  /**
   * The registration that conflicts by URL, or null when the error names no
   * URL, none is found, or the lookup fails (WEB-REPO-13).
   */
  const findConflict = async (
    url: string | undefined,
  ): Promise<RepositoryRegistrationReference | null> => {
    if (url === undefined) {
      return null;
    }
    const controller = new AbortController();
    lookupRef.current = controller;
    try {
      return await operations.findVerifiedRepositoryRegistration(
        url,
        controller.signal,
      );
    } catch {
      return null;
    }
  };

  const submit = async () => {
    if (isBusy) {
      return;
    }
    setAlert(undefined);
    const request = repositoryRegistrationCreateRequest(values);
    if (request === null) {
      setShowSummary(true);
      markUrl({ kind: "invalid" });
      return;
    }
    setShowSummary(false);
    setUrlError(undefined);
    try {
      const repository = await register.mutateAsync(request);
      // The cache already holds the registration; a user who left the page
      // stays where they are.
      if (isMountedRef.current) {
        onRegistered(repository);
      }
    } catch (error) {
      const outcome = repositoryRegisterFailure(error);
      switch (outcome.kind) {
        case "none":
          return;
        case "url":
          setCanRetry(false);
          markUrl(outcome.urlError);
          return;
        case "conflict": {
          setCanRetry(false);
          setIsLookingUp(true);
          const reference = await findConflict(outcome.conflictUrl);
          setIsLookingUp(false);
          setAlert({ kind: "conflict", reference });
          return;
        }
        case "alert":
          setCanRetry(outcome.canRetry);
          setAlert(outcome.alert);
          if (outcome.alert.kind === "no-response") {
            void invalidateLists();
          }
          return;
      }
    }
  };

  const change = (
    field: keyof RepositoryRegistrationFormValues,
    value: string,
  ) => {
    setValues((current) => ({ ...current, [field]: value }));
    // Changed entries are a new request, not a retry.
    setCanRetry(false);
    if (field === "url") {
      setUrlError(undefined);
    }
  };

  /** Puts the canonical URL in the URL field and sends nothing. */
  const applyCanonicalUrl = (url: string) => {
    setValues((current) => ({ ...current, url }));
    setUrlError(undefined);
    setShowSummary(false);
    focusField(urlFieldId);
  };

  const urlErrorMessage =
    urlError === undefined ? undefined : urlErrorText(intl, urlError);
  const urlLabel = intl.formatMessage(messages.urlLabel);
  const canonicalUrl =
    urlError?.kind === "not-canonical" ? urlError.canonicalUrl : undefined;

  return (
    <Modal
      aria-describedby={descriptionId}
      aria-labelledby={titleId}
      elementToFocus={`#${urlFieldId}`}
      isOpen
      onClose={isBusy ? undefined : onClose}
      variant={ModalVariant.medium}
    >
      <ModalHeader
        description={intl.formatMessage(messages.description)}
        descriptorId={descriptionId}
        labelId={titleId}
        title={intl.formatMessage(messages.title)}
      />
      <ModalBody>
        <Stack hasGutter>
          {showSummary && urlErrorMessage !== undefined ? (
            <StackItem>
              <Alert
                isInline
                title={intl.formatMessage(messages.errorSummaryTitle, {
                  count: 1,
                })}
                variant="danger"
              >
                <List>
                  <ListItem>
                    <a
                      href={`#${urlFieldId}`}
                      onClick={(event) => {
                        event.preventDefault();
                        focusField(urlFieldId);
                      }}
                    >
                      {intl.formatMessage(messages.errorSummaryEntry, {
                        error: urlErrorMessage,
                        field: urlLabel,
                      })}
                    </a>
                  </ListItem>
                </List>
              </Alert>
            </StackItem>
          ) : null}
          {alert ? (
            <StackItem>
              <FormAlert
                alert={alert}
                detailHref={detailHref}
                onLeave={onClose}
              />
            </StackItem>
          ) : null}
          <StackItem>
            <Form
              id={formId}
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                void submit();
              }}
            >
              <FormGroup fieldId={urlFieldId} isRequired label={urlLabel}>
                <TextInput
                  aria-describedby={
                    urlErrorMessage
                      ? `${urlFieldId}-error ${urlFieldId}-help`
                      : `${urlFieldId}-help`
                  }
                  id={urlFieldId}
                  isRequired
                  onChange={(_event, value) => {
                    change("url", value);
                  }}
                  type="text"
                  validated={urlErrorMessage ? "error" : "default"}
                  value={values.url}
                />
                <FormHelperText>
                  <HelperText>
                    <HelperTextItem id={`${urlFieldId}-help`}>
                      {intl.formatMessage(messages.urlHelp)}
                    </HelperTextItem>
                    {urlErrorMessage ? (
                      <HelperTextItem
                        id={`${urlFieldId}-error`}
                        variant="error"
                      >
                        {urlErrorMessage}
                      </HelperTextItem>
                    ) : null}
                  </HelperText>
                </FormHelperText>
                {canonicalUrl === undefined ? null : (
                  <Button
                    isInline
                    onClick={() => {
                      applyCanonicalUrl(canonicalUrl);
                    }}
                    variant="link"
                  >
                    {intl.formatMessage(messages.canonicalUrlAction)}
                  </Button>
                )}
              </FormGroup>
              <FormGroup
                fieldId={nameFieldId}
                label={intl.formatMessage(messages.nameLabel)}
              >
                <TextInput
                  aria-describedby={`${nameFieldId}-help`}
                  id={nameFieldId}
                  onChange={(_event, value) => {
                    change("name", value);
                  }}
                  type="text"
                  value={values.name}
                />
                <FormHelperText>
                  <HelperText>
                    <HelperTextItem id={`${nameFieldId}-help`}>
                      {intl.formatMessage(messages.nameHelp)}
                    </HelperTextItem>
                  </HelperText>
                </FormHelperText>
              </FormGroup>
            </Form>
          </StackItem>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          form={formId}
          isDisabled={isBusy}
          isLoading={isBusy}
          spinnerAriaValueText={intl.formatMessage(messages.submitting)}
          type="submit"
          variant="primary"
        >
          {intl.formatMessage(canRetry ? messages.retry : messages.submit)}
        </Button>
        <Button isDisabled={isBusy} onClick={onClose} variant="link">
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
