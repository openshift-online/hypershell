import {
  buildRepositorySourceLinks,
  RepositorySourceFile,
} from "@openshift-online/hypershell-gateway-management-ui";

import type { PlatformServiceAccount } from "../../application/platform-service-accounts/platform-service-account-types";
import { usePlatformServiceAccountRepositoryLinkContext } from "./use-platform-service-account-detail";

/**
 * The source file links of a repository-managed account (WEB-PSA-25,
 * WEB-UIEX-10): the declaring file of the account and its view and edit
 * links, or the import root, built by the shared link function. While the
 * `Repository` loads, after `403` or `404`, after any other failure, and
 * outside the detail page it shows nothing, so the surrounding text stays.
 */
export function PlatformServiceAccountSourceFile({
  account,
}: {
  account: Pick<
    PlatformServiceAccount,
    "repositoryId" | "sourceCommitSha" | "sourcePath"
  >;
}) {
  const context = usePlatformServiceAccountRepositoryLinkContext(account);
  if (!context.isSuccess) {
    return null;
  }
  return (
    <RepositorySourceFile
      links={buildRepositorySourceLinks(context.data, {
        sourceCommitSha: account.sourceCommitSha ?? "",
        sourcePath: account.sourcePath ?? "",
      })}
    />
  );
}
