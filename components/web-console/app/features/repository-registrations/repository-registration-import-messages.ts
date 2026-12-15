import { defineMessages } from "react-intl";

/**
 * Copy of the Import section of the detail page (WEB-REPO-17) and of the
 * Import problems column of the collection (WEB-REPO-18). The parts of an
 * import problem (`<Kind>`, `<name>`, `<reason>`, `<detail>`, and an
 * unrecognized line) are API data: they are passed as values and never
 * localized (WEB-REPO-10).
 */
export const repositoryImportMessages = defineMessages({
  sectionTitle: {
    id: "app.repositories.import.title",
    defaultMessage: "Import",
    description:
      "Heading of the Import section of the repository registration detail page.",
  },
  noProblem: {
    id: "app.repositories.import.noProblem",
    defaultMessage: "No import problem is reported.",
    description:
      "Import section text when the import status of a registration that may import is empty. It does not say that resources were imported.",
  },
  refused: {
    id: "app.repositories.import.refused",
    defaultMessage:
      "This registration does not import now. The Verification section above says what it needs.",
    description:
      "Import section text when the registration may not import (import_allowed false).",
  },
  unknownStatus: {
    id: "app.repositories.import.unknownStatus",
    defaultMessage: "Unknown",
    description:
      "Label of the unknown status of the Import section when the response does not say whether the registration imports.",
  },
  unknownText: {
    id: "app.repositories.import.unknownText",
    defaultMessage:
      "The console cannot tell whether this registration imports.",
    description:
      "Import section text when the response does not say whether the registration imports and the import status is empty.",
  },
  problemTitle: {
    id: "app.repositories.import.problem.title",
    defaultMessage: "{subject}: {reason}",
    description:
      "Title of an import problem alert. {subject} is the account name, or the Kind of the subject when it has no name (API data). {reason} is the short label of the reason.",
  },
  unrecognizedTitle: {
    id: "app.repositories.import.unrecognized.title",
    defaultMessage: "The console does not recognize the form of this line",
    description:
      "Title of an import problem alert for a line that does not have the form subject: reason: detail.",
  },
  columnImportProblems: {
    id: "app.repositories.list.column.importProblems",
    defaultMessage: "Import problems",
    description: "Registrations table column header.",
  },
  problemCount: {
    id: "app.repositories.import.problemCount",
    defaultMessage: "{count, plural, one {# problem} other {# problems}}",
    description:
      "Visible text of the Import problems cell of a registration row: the number of lines of its import status.",
  },
  problemCountLink: {
    id: "app.repositories.import.problemCountLink",
    defaultMessage:
      "{count, plural, one {# problem} other {# problems}}, import of {name}",
    description:
      "Accessible name of the link from the Import problems cell to the Import section. It starts with the visible count text. {name} is the registration name.",
  },
  reasonInvalidManifestLabel: {
    id: "app.repositories.import.reason.invalidManifest.label",
    defaultMessage: "Invalid manifest",
    description: "Short label of the import reason invalid_manifest.",
  },
  reasonInvalidManifestExplanation: {
    id: "app.repositories.import.reason.invalidManifest.explanation",
    defaultMessage:
      "The manifest breaks the rules for a declared account, for example a required field is missing or a field is not defined.",
    description:
      "One-sentence explanation of the import reason invalid_manifest.",
  },
  reasonForeignRepositoryLabel: {
    id: "app.repositories.import.reason.foreignRepository.label",
    defaultMessage: "Other repository trusted",
    description: "Short label of the import reason foreign_repository.",
  },
  reasonForeignRepositoryExplanation: {
    id: "app.repositories.import.reason.foreignRepository.explanation",
    defaultMessage:
      "A federated credential trusts another repository, or a provider of another forge; a repository declares an identity only for its own CI.",
    description:
      "One-sentence explanation of the import reason foreign_repository.",
  },
  reasonInvalidOwnerLabel: {
    id: "app.repositories.import.reason.invalidOwner.label",
    defaultMessage: "Invalid owner",
    description: "Short label of the import reason invalid_owner.",
  },
  reasonInvalidOwnerExplanation: {
    id: "app.repositories.import.reason.invalidOwner.explanation",
    defaultMessage:
      "An entry of spec.owners is not a HyperShell user, or is the user of an account.",
    description: "One-sentence explanation of the import reason invalid_owner.",
  },
  reasonNameTakenLabel: {
    id: "app.repositories.import.reason.nameTaken.label",
    defaultMessage: "Name taken",
    description: "Short label of the import reason name_taken.",
  },
  reasonNameTakenExplanation: {
    id: "app.repositories.import.reason.nameTaken.explanation",
    defaultMessage:
      "An account with this name exists that this registration did not import, and HyperShell does not take it over.",
    description: "One-sentence explanation of the import reason name_taken.",
  },
  reasonRepositoryNotVerifiedLabel: {
    id: "app.repositories.import.reason.repositoryNotVerified.label",
    defaultMessage: "Import not allowed",
    description: "Short label of the import reason repository_not_verified.",
  },
  reasonRepositoryNotVerifiedExplanation: {
    id: "app.repositories.import.reason.repositoryNotVerified.explanation",
    defaultMessage:
      "This registration may not import, so HyperShell imports none of its accounts.",
    description:
      "One-sentence explanation of the import reason repository_not_verified.",
  },
  reasonInvalidContentLabel: {
    id: "app.repositories.import.reason.invalidContent.label",
    defaultMessage: "Invalid field",
    description: "Short label of the import reason invalid_content.",
  },
  reasonInvalidContentExplanation: {
    id: "app.repositories.import.reason.invalidContent.explanation",
    defaultMessage: "A declared field is not valid.",
    description:
      "One-sentence explanation of the import reason invalid_content.",
  },
  reasonFieldNotSupportedByProviderLabel: {
    id: "app.repositories.import.reason.fieldNotSupportedByProvider.label",
    defaultMessage: "Subject key not supported",
    description:
      "Short label of the import reason field_not_supported_by_provider.",
  },
  reasonFieldNotSupportedByProviderExplanation: {
    id:
      "app.repositories.import.reason.fieldNotSupportedByProvider.explanation",
    defaultMessage:
      "A federated credential uses a subject key that the forge of its provider does not define.",
    description:
      "One-sentence explanation of the import reason field_not_supported_by_provider.",
  },
  reasonEventNotAllowedLabel: {
    id: "app.repositories.import.reason.eventNotAllowed.label",
    defaultMessage: "Event not allowed",
    description: "Short label of the import reason event_not_allowed.",
  },
  reasonEventNotAllowedExplanation: {
    id: "app.repositories.import.reason.eventNotAllowed.explanation",
    defaultMessage:
      "A federated credential lists an event that HyperShell does not allow.",
    description:
      "One-sentence explanation of the import reason event_not_allowed.",
  },
  reasonNotDefaultBranchRootLabel: {
    id: "app.repositories.import.reason.notDefaultBranchRoot.label",
    defaultMessage: "Not on the default branch",
    description: "Short label of the import reason not_default_branch_root.",
  },
  reasonNotDefaultBranchRootExplanation: {
    id: "app.repositories.import.reason.notDefaultBranchRoot.explanation",
    defaultMessage:
      "The declaration is not in the .hypershell directory of the default branch that the forge reports.",
    description:
      "One-sentence explanation of the import reason not_default_branch_root.",
  },
  reasonPruneRefusedLabel: {
    id: "app.repositories.import.reason.pruneRefused.label",
    defaultMessage: "Removal refused",
    description: "Short label of the import reason prune_refused.",
  },
  reasonPruneRefusedExplanation: {
    id: "app.repositories.import.reason.pruneRefused.explanation",
    defaultMessage:
      "The declaration was removed, but the account is the only owner of a gateway, so HyperShell disabled the account and kept it.",
    description: "One-sentence explanation of the import reason prune_refused.",
  },
  reasonImportErrorLabel: {
    id: "app.repositories.import.reason.importError.label",
    defaultMessage: "Import error",
    description: "Short label of the import reason import_error.",
  },
  reasonImportErrorContentExplanation: {
    id: "app.repositories.import.reason.importError.contentExplanation",
    defaultMessage:
      "HyperShell could not read or render the content of the repository, so the import pass imported and removed nothing; HyperShell reads the content again at the next import pass.",
    description:
      "One-sentence explanation of the import reason import_error for the subject Repository (the content line).",
  },
  reasonImportErrorCallExplanation: {
    id: "app.repositories.import.reason.importError.callExplanation",
    defaultMessage:
      "A call of the import failed; HyperShell tries again at the next import pass.",
    description:
      "One-sentence explanation of the import reason import_error for a subject other than Repository.",
  },
  reasonUnknownExplanation: {
    id: "app.repositories.import.reason.unknown.explanation",
    defaultMessage: "The console does not know this reason.",
    description:
      "Explanation of an import reason that the console does not know. The raw reason is shown as its label.",
  },
});
