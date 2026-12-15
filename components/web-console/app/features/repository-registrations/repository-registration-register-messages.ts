import { defineMessages } from "react-intl";

/**
 * Copy of the register action and the register form (WEB-REPO-12,
 * WEB-REPO-13, WEB-REPO-10). An API `reason` and every URL are data and are
 * rendered only as React text.
 */
export const repositoryRegisterMessages = defineMessages({
  action: {
    id: "app.repositories.register.action",
    defaultMessage: "Register repository",
    description:
      "Primary action of the repository registrations collection page that opens the register form.",
  },
  title: {
    id: "app.repositories.register.title",
    defaultMessage: "Register repository",
    description: "Title of the register form modal.",
  },
  description: {
    id: "app.repositories.register.description",
    defaultMessage:
      "A registration connects the repository to HyperShell. A maintainer of the repository then verifies it by committing a registration file, which the next page explains. Only a public repository on github.com can verify.",
    description: "Description of the register form modal.",
  },
  urlLabel: {
    id: "app.repositories.register.urlLabel",
    defaultMessage: "Repository URL",
    description: "Label of the repository URL field.",
  },
  urlHelp: {
    id: "app.repositories.register.urlHelp",
    defaultMessage:
      "The URL of a public GitHub repository on github.com, for example https://github.com/acme/app. The Git form git@github.com:acme/app.git is also accepted.",
    description: "Helper text of the repository URL field.",
  },
  nameLabel: {
    id: "app.repositories.register.nameLabel",
    defaultMessage: "Name",
    description: "Label of the optional registration name field.",
  },
  nameHelp: {
    id: "app.repositories.register.nameHelp",
    defaultMessage:
      "A name for the registration in HyperShell. When it is empty, the name is the repository path, for example acme/app.",
    description: "Helper text of the registration name field.",
  },
  errorSummaryTitle: {
    id: "app.repositories.register.errorSummaryTitle",
    defaultMessage:
      "{count, plural, one {Fix # field} other {Fix # fields}} before you continue",
    description: "Title of the danger alert that lists the invalid fields.",
  },
  errorSummaryEntry: {
    id: "app.repositories.register.errorSummaryEntry",
    defaultMessage: "{field}: {error}",
    description:
      "One entry of the form error summary: the field label and its error. The entry links to the field.",
  },
  urlInvalid: {
    id: "app.repositories.register.urlInvalid",
    defaultMessage:
      "Enter the repository URL as https://github.com/owner/repository or git@github.com:owner/repository.git.",
    description:
      "Error of the repository URL field when the entry is not an accepted URL form.",
  },
  urlInvalidRefused: {
    id: "app.repositories.register.urlInvalidRefused",
    defaultMessage:
      "Enter the repository URL as https://github.com/owner/repository or git@github.com:owner/repository.git. No registration was created.",
    description:
      "Error of the repository URL field when the API server refuses the URL form.",
  },
  notPublic: {
    id: "app.repositories.register.notPublic",
    defaultMessage:
      "The repository is not public on GitHub, or it cannot be read without signing in. Only a public repository can be registered on this instance. No registration was created.",
    description:
      "Error of the repository URL field after a 400 repository_not_public response.",
  },
  notCanonical: {
    id: "app.repositories.register.notCanonical",
    defaultMessage:
      "The repository has moved. Its current URL is {url}. No registration was created.",
    description:
      "Error of the repository URL field after a 400 repository_url_not_canonical response. {url} is the canonical URL.",
  },
  notCanonicalWithoutUrl: {
    id: "app.repositories.register.notCanonicalWithoutUrl",
    defaultMessage:
      "The repository has moved. Register its current URL. No registration was created.",
    description:
      "Error of the repository URL field after a 400 repository_url_not_canonical response that names no URL.",
  },
  canonicalUrlAction: {
    id: "app.repositories.register.useCanonicalUrl",
    defaultMessage: "Use the current URL",
    description:
      "Action that puts the canonical URL in the repository URL field and sends nothing.",
  },
  hostNotSupported: {
    id: "app.repositories.register.hostNotSupported",
    defaultMessage:
      "Only repositories on github.com can be registered on this instance. No registration was created.",
    description:
      "Error of the repository URL field after a 400 repository_host_not_supported response.",
  },
  refusedTitle: {
    id: "app.repositories.register.refusedTitle",
    defaultMessage: "No registration was created",
    description:
      "Title of the form alert after another 400 response; the body is the API reason.",
  },
  conflictTitle: {
    id: "app.repositories.register.conflictTitle",
    defaultMessage: "The repository already has a verified registration",
    description: "Title of the form alert after a 409 repository_url_conflict.",
  },
  conflictBody: {
    id: "app.repositories.register.conflictBody",
    defaultMessage:
      "It cannot be registered again, so no registration was created.",
    description: "Body of the form alert after a 409 repository_url_conflict.",
  },
  conflictNotVisibleBody: {
    id: "app.repositories.register.conflictNotVisibleBody",
    defaultMessage:
      "It cannot be registered again, so no registration was created. Only the registrant, the owners, and platform administrators see a registration, so it might not be listed for you.",
    description:
      "Body of the form alert after a 409 repository_url_conflict when the verified registration is not visible to the user or not known (PLAT-DATA-41).",
  },
  conflictFallbackLink: {
    id: "app.repositories.register.conflictFallbackLink",
    defaultMessage: "See the verified registrations",
    description:
      "Link to the collection page filtered to Verified when the verified registration is not known.",
  },
  pendingLimitTitle: {
    id: "app.repositories.register.pendingLimitTitle",
    defaultMessage: "You hold the most pending registrations that are allowed",
    description:
      "Title of the form alert after a 429 repository_pending_limit.",
  },
  pendingLimitBody: {
    id: "app.repositories.register.pendingLimitBody",
    defaultMessage:
      "Delete a pending registration or verify it before you register another repository. No registration was created.",
    description: "Body of the form alert after a 429 repository_pending_limit.",
  },
  pendingLimitLink: {
    id: "app.repositories.register.pendingLimitLink",
    defaultMessage: "See your pending registrations",
    description: "Link to the collection page filtered to Pending.",
  },
  forgeUnavailableTitle: {
    id: "app.repositories.register.forgeUnavailableTitle",
    defaultMessage: "GitHub did not answer",
    description: "Title of the danger alert after a 503 forge_unavailable.",
  },
  forgeUnavailableBody: {
    id: "app.repositories.register.forgeUnavailableBody",
    defaultMessage:
      "GitHub did not answer the check that the repository is public. Try again later. No registration was created.",
    description: "Body of the danger alert after a 503 forge_unavailable.",
  },
  deniedTitle: {
    id: "app.repositories.register.deniedTitle",
    defaultMessage: "You cannot register repositories",
    description: "Title of the form alert after a 403 response.",
  },
  deniedBody: {
    id: "app.repositories.register.deniedBody",
    defaultMessage:
      "Gateway creators and platform admins register repositories. No registration was created.",
    description: "Body of the form alert after a 403 response.",
  },
  failedTitle: {
    id: "app.repositories.register.failedTitle",
    defaultMessage: "The registration request failed",
    description:
      "Title of the danger alert after a server error without its own message.",
  },
  failedBody: {
    id: "app.repositories.register.failedBody",
    defaultMessage: "Try again. No registration was created.",
    description:
      "Body of the danger alert after a server error without its own message.",
  },
  noResponseTitle: {
    id: "app.repositories.register.noResponseTitle",
    defaultMessage: "The registration may have been created",
    description:
      "Title of the warning after the register request got no response.",
  },
  noResponseBody: {
    id: "app.repositories.register.noResponseBody",
    defaultMessage:
      "The API server did not answer. Check the repository registrations before you register again.",
    description:
      "Body of the warning after the register request got no response.",
  },
  noResponseLink: {
    id: "app.repositories.register.noResponseLink",
    defaultMessage: "Check the repository registrations",
    description: "Link to the collection page after no response.",
  },
  submit: {
    id: "app.repositories.register.submit",
    defaultMessage: "Register",
    description: "Submit action of the register form.",
  },
  submitting: {
    id: "app.repositories.register.submitting",
    defaultMessage: "Registering the repository",
    description:
      "Accessible text of the submit action's progress while the request is in flight.",
  },
  retry: {
    id: "app.repositories.register.retry",
    defaultMessage: "Try again",
    description:
      "Submit action of the register form after a failure that can be retried.",
  },
  cancel: {
    id: "app.repositories.register.cancel",
    defaultMessage: "Cancel",
    description: "Cancel action of the register form; it sends nothing.",
  },
});
