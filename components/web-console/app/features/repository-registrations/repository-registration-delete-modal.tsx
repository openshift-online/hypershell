import {
  AlertModalHeader,
  RepositorySourceFile,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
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
  ModalVariant,
  Spinner,
  Stack,
  StackItem,
  TextInput,
  Title,
} from "@patternfly/react-core";
import { useEffect, useId, useRef, useState } from "react";
import { useIntl, type IntlShape, type MessageDescriptor } from "react-intl";

import {
  matchesRepositoryDeleteConfirmation,
  repositoryDeleteConfirmationKind,
  repositoryDeleteSourceLinks,
  repositoryRegistrationPath,
} from "../../application/repository-registrations/repository-registration-delete";
import { repositoryRegistrationFailureKind } from "../../application/repository-registrations/repository-registration-operations";
import {
  repositoryDeleteIncompleteCode,
  repositoryInUseCode,
  type RepositoryDeleteConfirmationKind,
  type RepositoryDeleteEntryPoint,
  type RepositoryImportedResourceKind,
  type RepositoryRegistration,
} from "../../application/repository-registrations/repository-registration-types";
import styles from "./repository-registration-delete-modal.module.css";
import { repositoryRegistrationError } from "./repository-registration-errors";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import { RepositoryVerificationState } from "./repository-registration-status";
import {
  useRepositoryRegistrationToasts,
  type RepositoryRegistrationToast,
} from "./repository-registration-toasts";
import {
  useDeleteRepositoryRegistration,
  useRepositoryDeleteCache,
  useRepositoryRegistration,
  useRepositoryRegistrationOperations,
} from "./use-repository-registrations";

/** The ID of the typed confirmation field, focused when it applies. */
export const repositoryDeleteFieldId = "repository-delete-confirmation";
/** The ID of Cancel, focused when no typed confirmation applies. */
export const repositoryDeleteCancelId = "repository-delete-cancel";

/** A delete that left the registration gone (WEB-REPO-16). */
export type RepositoryDeleteOutcome = "already-deleted" | "deleted";

/** Why the modal closed: `deleted` after a `204` or `404`. */
export type RepositoryDeleteCloseReason = "deleted";

/** The result of a delete that keeps the modal open (WEB-REPO-16). */
type DeleteResult =
  | { detail?: string; kind: "in-use" }
  | { kind: "denied" }
  | { detail?: string; kind: "incomplete" }
  | { kind: "failed" }
  | { kind: "no-response" };

type DeleteFailure =
  DeleteResult | { kind: "already-deleted" } | { kind: "cancelled" };

/** Maps a delete failure to its result row of WEB-REPO-16. */
function classifyDeleteFailure(error: unknown): DeleteFailure {
  const kind = repositoryRegistrationFailureKind(error);
  const typed = repositoryRegistrationError(error);
  if (kind === "cancelled") {
    return { kind: "cancelled" };
  }
  if (kind === "not-found") {
    return { kind: "already-deleted" };
  }
  if (kind === "denied") {
    return { kind: "denied" };
  }
  if (typed?.noResponse === true) {
    return { kind: "no-response" };
  }
  if (kind === "conflicted" && typed?.code === repositoryInUseCode) {
    return { detail: typed.detail, kind: "in-use" };
  }
  if (
    kind === "unavailable" &&
    typed?.statusCode === 503 &&
    typed.code === repositoryDeleteIncompleteCode
  ) {
    return { detail: typed.detail, kind: "incomplete" };
  }
  return { kind: "failed" };
}

/**
 * The toast of a delete that left the registration gone (WEB-REPO-16): a
 * success toast that names the registration, and says that its imported
 * resources were removed when there were any; or an info toast for `404`.
 */
export function repositoryDeleteToast(
  intl: IntlShape,
  name: string,
  outcome: RepositoryDeleteOutcome,
  hadImportedResources: boolean,
): RepositoryRegistrationToast {
  if (outcome === "already-deleted") {
    return {
      title: intl.formatMessage(messages.alreadyDeletedToastTitle, { name }),
      variant: "info",
    };
  }
  return {
    ...(hadImportedResources
      ? { body: intl.formatMessage(messages.deletedToastImportsBody) }
      : {}),
    title: intl.formatMessage(messages.deletedToastTitle, { name }),
    variant: "success",
  };
}

const kindLabels: Readonly<Record<string, MessageDescriptor>> = {
  AgentRuntime: messages.deleteKindAgentRuntime,
  CITrust: messages.deleteKindCiTrust,
  Gateway: messages.deleteKindGateway,
  InferenceRoute: messages.deleteKindInferenceRoute,
  PlatformServiceAccount: messages.deleteKindPlatformServiceAccount,
  ProviderBinding: messages.deleteKindProviderBinding,
  ProviderSpec: messages.deleteKindProviderSpec,
  SandboxTemplate: messages.deleteKindSandboxTemplate,
  SecretSource: messages.deleteKindSecretSource,
};

function kindCountLabel(intl: IntlShape, kind: string, count: number) {
  const label = kindLabels[kind];
  return label === undefined
    ? intl.formatMessage(messages.deleteKindOther, { count, kind })
    : intl.formatMessage(label, { count });
}

function byCodeUnit([left]: [string, number], [right]: [string, number]) {
  if (left < right) {
    return -1;
  }
  return left > right ? 1 : 0;
}

/**
 * Names of one imported Kind, with the number of names not shown. Each name is
 * followed by the source file links of WEB-UIEX-10, built from the matching
 * object of `sources` and the registration (WEB-REPO-15).
 */
function NamedResources({
  count,
  intro,
  kind,
  more,
  names,
  repository,
}: Readonly<{
  count: number;
  intro: string;
  kind: RepositoryImportedResourceKind;
  more: string | undefined;
  names: readonly string[];
  repository: RepositoryRegistration;
}>) {
  if (count === 0 && names.length === 0) {
    return null;
  }
  return (
    <ListItem>
      {intro}
      <List>
        {names.map((resourceName, index) => (
          <ListItem key={`${resourceName}-${String(index)}`}>
            {resourceName}
            <RepositorySourceFile
              links={repositoryDeleteSourceLinks(
                repository,
                kind,
                resourceName,
              )}
            />
          </ListItem>
        ))}
        {more === undefined ? null : <ListItem>{more}</ListItem>}
      </List>
    </ListItem>
  );
}

/** What the delete removes, as the table "Impact" of WEB-REPO-15 states. */
function DeleteImpact({
  repository,
}: Readonly<{ repository: RepositoryRegistration }>) {
  const intl = useIntl();
  const impact = repository.importedResources;
  const verificationMode = repository.verificationMode;
  if (impact === undefined) {
    return (
      <List>
        <ListItem>{intl.formatMessage(messages.deleteImpactUnknown)}</ListItem>
      </List>
    );
  }
  const gatewayCount = Math.max(
    impact.counts.Gateway ?? 0,
    impact.gateways.length,
  );
  const accountCount = Math.max(
    impact.counts.PlatformServiceAccount ?? 0,
    impact.platformServiceAccounts.length,
  );
  const moreGateways = gatewayCount - impact.gateways.length;
  const moreAccounts = accountCount - impact.platformServiceAccounts.length;
  const trusts = impact.registeredCiTrusts;
  return (
    <List>
      {impact.total === 0 ? (
        <ListItem>{intl.formatMessage(messages.deleteImpactNone)}</ListItem>
      ) : (
        <>
          <ListItem>
            {intl.formatMessage(messages.deleteImpactTotal, {
              total: impact.total,
            })}
            <List>
              {Object.entries(impact.counts)
                .sort(byCodeUnit)
                .map(([kind, count]) => (
                  <ListItem key={kind}>
                    {kindCountLabel(intl, kind, count)}
                  </ListItem>
                ))}
            </List>
          </ListItem>
          <NamedResources
            count={gatewayCount}
            intro={intl.formatMessage(messages.deleteGateways, {
              count: gatewayCount,
            })}
            more={
              moreGateways > 0
                ? intl.formatMessage(messages.deleteGatewaysMore, {
                    count: moreGateways,
                  })
                : undefined
            }
            kind="Gateway"
            names={impact.gateways}
            repository={repository}
          />
          <NamedResources
            count={accountCount}
            intro={intl.formatMessage(messages.deletePlatformServiceAccounts, {
              count: accountCount,
            })}
            more={
              moreAccounts > 0
                ? intl.formatMessage(
                    messages.deletePlatformServiceAccountsMore,
                    { count: moreAccounts },
                  )
                : undefined
            }
            kind="PlatformServiceAccount"
            names={impact.platformServiceAccounts}
            repository={repository}
          />
        </>
      )}
      {trusts > 0 ? (
        <ListItem>
          {intl.formatMessage(
            verificationMode === "enforce"
              ? messages.deleteCiTrustsEnforce
              : messages.deleteCiTrustsObserve,
            { count: trusts },
          )}
        </ListItem>
      ) : null}
    </List>
  );
}

/**
 * The in-use alert (WEB-REPO-15, WEB-REPO-16): the server text, shown only as
 * React text, then what to do.
 */
function InUseAlert({
  detail,
  id,
  isResult,
  name,
}: Readonly<{
  detail: string | undefined;
  id: string;
  isResult: boolean;
  name: string;
}>) {
  const intl = useIntl();
  return (
    <Alert
      id={id}
      isInline
      isLiveRegion={isResult}
      title={intl.formatMessage(
        isResult ? messages.deleteInUseTitle : messages.deleteRefusedTitle,
        { name },
      )}
      variant="warning"
    >
      {detail === undefined ? null : <Content component="p">{detail}</Content>}
      {isResult ? (
        <Content component="p">
          {intl.formatMessage(messages.deleteInUseNothingChanged)}
        </Content>
      ) : null}
      <Content component="p">
        {intl.formatMessage(messages.deleteInUseGuidance)}
      </Content>
    </Alert>
  );
}

/** The inline alert of a delete result that keeps the modal open. */
function DeleteResultAlert({
  id,
  name,
  result,
}: Readonly<{ id: string; name: string; result: DeleteResult }>) {
  const intl = useIntl();
  switch (result.kind) {
    case "in-use":
      return <InUseAlert detail={result.detail} id={id} isResult name={name} />;
    case "denied":
      return (
        <Alert
          id={id}
          isInline
          isLiveRegion
          title={intl.formatMessage(messages.deleteDeniedTitle, { name })}
          variant="danger"
        >
          {intl.formatMessage(messages.deleteDeniedBody)}
        </Alert>
      );
    case "incomplete":
      return (
        <Alert
          id={id}
          isInline
          isLiveRegion
          title={intl.formatMessage(messages.deleteIncompleteTitle, { name })}
          variant="danger"
        >
          <Content component="p">
            {intl.formatMessage(messages.deleteIncompleteBody)}
          </Content>
          {result.detail === undefined ? null : (
            <Content component="p">{result.detail}</Content>
          )}
        </Alert>
      );
    case "no-response":
      return (
        <Alert
          id={id}
          isInline
          isLiveRegion
          title={intl.formatMessage(messages.deleteUnknownTitle)}
          variant="warning"
        >
          {intl.formatMessage(messages.deleteUnknownBody, { name })}
        </Alert>
      );
    case "failed":
      return (
        <Alert
          id={id}
          isInline
          isLiveRegion
          title={intl.formatMessage(messages.deleteFailedTitle)}
          variant="danger"
        >
          {intl.formatMessage(messages.deleteFailedBody, { name })}
        </Alert>
      );
  }
}

export interface RepositoryRegistrationDeleteModalProps {
  entryPoint: RepositoryDeleteEntryPoint;
  onClose: (reason?: RepositoryDeleteCloseReason) => void;
  /**
   * Reports a delete that left the registration gone, with its toast. The
   * detail page navigates to the collection page with the toast, and keeps the
   * modal mounted until that route change unmounts both. The modal forgets the
   * deleted registration when it unmounts, after every other observer of the
   * detail query is gone (WEB-REPO-08). Without it, the modal shows the toast
   * in the area's toast group.
   */
  onDeleted?: (toast: RepositoryRegistrationToast) => Promise<void> | void;
  /** The registration of the list row or the detail. */
  repository: RepositoryRegistration;
}

/**
 * The delete confirmation of a registration (WEB-REPO-15, WEB-REPO-16): a
 * small modal with the shared alert header, the impact read from the detail
 * query, the typed confirmation when the delete stops more than the
 * registration, and each result of the delete. Server text is shown only as
 * React text.
 */
export function RepositoryRegistrationDeleteModal({
  entryPoint,
  onClose,
  onDeleted,
  repository,
}: RepositoryRegistrationDeleteModalProps) {
  const intl = useIntl();
  const operations = useRepositoryRegistrationOperations();
  const pushToast = useRepositoryRegistrationToasts();
  const cache = useRepositoryDeleteCache();
  const deletion = useDeleteRepositoryRegistration(repository.id);
  const { query: detail } = useRepositoryRegistration(repository.id);
  const titleId = useId();
  const helpId = useId();
  const refusalId = useId();
  const resultId = useId();
  const [entry, setEntry] = useState("");
  const [result, setResult] = useState<DeleteResult>();
  const recordedRef = useRef(false);
  const typedFocusRef = useRef(false);
  const goneRef = useRef(false);
  const { forget } = cache;

  // A row opens the modal with possibly stale cache data: the impact counts
  // only once the detail is fresh (WEB-REPO-08, WEB-REPO-15). It is fresh
  // when it was fresh as the modal opened, or was read after that. Once
  // fresh, it stays shown through later background refetches (window focus,
  // polling, the refetch after a delete result), so the typed entry, focus,
  // and the confirm action are kept; refetched data still updates it.
  const [openedAt] = useState(() => Date.now());
  const [wasFreshAtOpen] = useState(
    () => detail.data !== undefined && !detail.isStale,
  );
  const hasCurrentImpact =
    detail.data !== undefined &&
    (wasFreshAtOpen || detail.dataUpdatedAt >= openedAt);
  const impactState: "error" | "loaded" | "loading" = hasCurrentImpact
    ? "loaded"
    : detail.isError && !detail.isFetching
      ? "error"
      : "loading";
  const loaded = hasCurrentImpact ? detail.data : undefined;
  const current = detail.data ?? repository;
  const name = current.name || repository.name;
  const path = repositoryRegistrationPath(current);
  // After a `403` or a `409` `repository_in_use` result, the confirmation
  // keeps the kind that it had when the user confirmed: the refetch after the
  // result can change the impact (a user who may no longer delete reads no
  // impact), but the modal does not change its form under the result alert
  // (WEB-REPO-16).
  const [pinnedConfirmation, setPinnedConfirmation] =
    useState<RepositoryDeleteConfirmationKind>();
  const readConfirmation: RepositoryDeleteConfirmationKind | undefined =
    loaded === undefined
      ? impactState === "error"
        ? "unavailable"
        : undefined
      : repositoryDeleteConfirmationKind(loaded);
  const confirmation = pinnedConfirmation ?? readConfirmation;
  const isTyped = confirmation === "typed";
  const isRefused = confirmation === "refused";
  const matches = matchesRepositoryDeleteConfirmation(entry, path);
  const isPending = deletion.isPending;

  // One delete-requested fact per opened confirmation, when its impact is
  // known or its load fails (WEB-REPO-09).
  useEffect(() => {
    if (confirmation === undefined || recordedRef.current) {
      return;
    }
    recordedRef.current = true;
    operations.recordRepositoryDeleteRequested(entryPoint, confirmation);
  }, [confirmation, entryPoint, operations]);

  // After a delete that left the registration gone, the detail query goes
  // when the modal unmounts. The list page unmounts it on close. The detail
  // page keeps it mounted until the route change unmounts the page with it:
  // React runs the page's cleanup, which ends its detail observer, before this
  // one. A forget while the modal or the page still observes the query would
  // let the next render read the deleted registration again (WEB-REPO-08).
  useEffect(
    () => () => {
      if (goneRef.current) {
        void forget(repository.id);
      }
    },
    [forget, repository.id],
  );

  // A row opens the modal while the impact loads, with focus on Cancel. When
  // the typed confirmation then applies, focus moves to its field
  // (WEB-REPO-10).
  useEffect(() => {
    if (!isTyped || typedFocusRef.current) {
      return;
    }
    typedFocusRef.current = true;
    // Focus moves unless the user is already typing in a field.
    if (!(document.activeElement instanceof HTMLInputElement)) {
      document.getElementById(repositoryDeleteFieldId)?.focus();
    }
  }, [isTyped]);

  // After a `403` or no response, the console refetches the registration.
  // When that refetch finds it gone (`404`), the delete applied or another
  // user deleted it: the `404` row applies (WEB-REPO-16), and the modal does
  // not wait for a retry.
  const goneAfterResult =
    (result?.kind === "denied" || result?.kind === "no-response") &&
    detail.isError &&
    !detail.isFetching &&
    classifyDeleteFailure(detail.error).kind === "already-deleted";
  const finishedRef = useRef(false);

  let disabledDescription: string | undefined;
  let isConfirmDisabled = impactState !== "loaded";
  if (result?.kind === "in-use" || result?.kind === "denied") {
    isConfirmDisabled = true;
    disabledDescription = resultId;
  } else if (isRefused) {
    isConfirmDisabled = true;
    disabledDescription = refusalId;
  } else if (isTyped && !matches) {
    isConfirmDisabled = true;
    disabledDescription = helpId;
  }
  const canRetry = result?.kind === "incomplete" || result?.kind === "failed";

  const finish = async (outcome: RepositoryDeleteOutcome) => {
    const hadImportedResources =
      (detail.data?.importedResources?.total ?? 0) > 0;
    const toast = repositoryDeleteToast(
      intl,
      name,
      outcome,
      hadImportedResources,
    );
    // Set before the detail page navigates away, which can unmount the modal.
    goneRef.current = true;
    if (onDeleted === undefined) {
      pushToast(toast);
    } else {
      await onDeleted(toast);
    }
    onClose("deleted");
  };

  useEffect(() => {
    if (!goneAfterResult || finishedRef.current) {
      return;
    }
    finishedRef.current = true;
    void finish("already-deleted");
  });

  const confirm = async () => {
    // Once a result left the registration gone, the modal waits for its caller
    // to close it or navigate away, and sends no second delete.
    if (isPending || isConfirmDisabled || goneRef.current) {
      return;
    }
    setResult(undefined);
    try {
      await deletion.mutateAsync();
    } catch (error) {
      const failure = classifyDeleteFailure(error);
      switch (failure.kind) {
        case "cancelled":
          return;
        case "already-deleted":
          await finish("already-deleted");
          return;
        case "in-use":
          setPinnedConfirmation(confirmation);
          setResult(failure);
          void cache.refresh(repository.id, { lists: false });
          return;
        case "incomplete":
          setResult(failure);
          void cache.refresh(repository.id, { lists: false });
          return;
        case "denied":
          setPinnedConfirmation(confirmation);
          setResult(failure);
          void cache.refresh(repository.id, { lists: true });
          return;
        case "no-response":
          setResult(failure);
          void cache.refresh(repository.id, { lists: true });
          return;
        case "failed":
          setResult(failure);
          return;
      }
    }
    await finish("deleted");
  };

  const close = () => {
    onClose();
  };

  return (
    <Modal
      aria-labelledby={titleId}
      elementToFocus={`#${isTyped ? repositoryDeleteFieldId : repositoryDeleteCancelId}`}
      isOpen
      onClose={isPending ? undefined : close}
      variant={ModalVariant.small}
    >
      <AlertModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.deleteTitle, { name })}
      />
      <ModalBody className={styles.body}>
        <Stack hasGutter>
          {result === undefined ? null : (
            <StackItem>
              <DeleteResultAlert id={resultId} name={name} result={result} />
            </StackItem>
          )}
          <StackItem>
            <DescriptionList isCompact isHorizontal>
              <DescriptionListGroup>
                <DescriptionListTerm>
                  {intl.formatMessage(messages.deleteRepository)}
                </DescriptionListTerm>
                <DescriptionListDescription>{path}</DescriptionListDescription>
              </DescriptionListGroup>
              <DescriptionListGroup>
                <DescriptionListTerm>
                  {intl.formatMessage(messages.deleteState)}
                </DescriptionListTerm>
                <DescriptionListDescription>
                  <RepositoryVerificationState
                    state={current.verificationState}
                  />
                </DescriptionListDescription>
              </DescriptionListGroup>
            </DescriptionList>
          </StackItem>
          <StackItem>
            <Content component="p">
              {intl.formatMessage(messages.deletePermanent)}
            </Content>
          </StackItem>
          {isRefused && result?.kind !== "in-use" ? (
            <StackItem>
              <InUseAlert
                detail={loaded?.importedResources?.deleteRefusal}
                id={refusalId}
                isResult={false}
                name={name}
              />
            </StackItem>
          ) : null}
          <StackItem>
            <Title headingLevel="h2" size="md">
              {intl.formatMessage(messages.deleteImpactTitle)}
            </Title>
          </StackItem>
          <StackItem>
            {impactState === "loading" ? (
              <Spinner
                aria-label={intl.formatMessage(messages.deleteImpactLoading)}
                size="lg"
              />
            ) : null}
            {impactState === "error" ? (
              <Alert
                actionLinks={
                  <AlertActionLink
                    onClick={() => {
                      void detail.refetch();
                    }}
                  >
                    {intl.formatMessage(messages.retry)}
                  </AlertActionLink>
                }
                isInline
                title={intl.formatMessage(messages.deleteImpactError)}
                variant="danger"
              />
            ) : null}
            {loaded === undefined ? null : (
              <DeleteImpact repository={loaded} />
            )}
          </StackItem>
          {isTyped ? (
            <StackItem>
              <Form
                onSubmit={(event) => {
                  event.preventDefault();
                  void confirm();
                }}
              >
                <FormGroup
                  fieldId={repositoryDeleteFieldId}
                  label={intl.formatMessage(messages.deleteTypedLabel)}
                >
                  <TextInput
                    aria-describedby={helpId}
                    autoComplete="off"
                    id={repositoryDeleteFieldId}
                    onChange={(_event, value) => {
                      setEntry(value);
                    }}
                    spellCheck={false}
                    type="text"
                    value={entry}
                  />
                  <FormHelperText>
                    <HelperText>
                      <HelperTextItem id={helpId}>
                        {intl.formatMessage(messages.deleteTypedHelp, {
                          path,
                        })}
                      </HelperTextItem>
                    </HelperText>
                  </FormHelperText>
                </FormGroup>
              </Form>
            </StackItem>
          ) : null}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button
          aria-describedby={isPending ? undefined : disabledDescription}
          isAriaDisabled={isConfirmDisabled || isPending}
          isLoading={isPending}
          onClick={() => {
            void confirm();
          }}
          spinnerAriaValueText={intl.formatMessage(messages.deleting)}
          variant="danger"
        >
          {intl.formatMessage(
            canRetry ? messages.deleteRetry : messages.deleteConfirm,
          )}
        </Button>
        <Button
          id={repositoryDeleteCancelId}
          isDisabled={isPending}
          onClick={close}
          variant="link"
        >
          {intl.formatMessage(messages.deleteCancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
