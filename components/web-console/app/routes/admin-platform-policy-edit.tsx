import { useRetry } from "@openshift-online/hypershell-gateway-management-ui";
import type { ReactElement } from "react";
import { useNavigate, useParams } from "react-router";

import { platformPolicyOperations } from "../composition/platform-policy-composition";
import { PlatformPolicyFormPage } from "../features/platform-policies/platform-policy-form-page";
import {
  PlatformPolicyLoadState,
  type PlatformPolicyLoadStatus,
} from "../features/platform-policies/platform-policy-load-state";
import { RequirePlatformPolicyAdmin } from "../features/platform-policies/require-platform-policy-admin";
import { usePlatformPolicyEditor } from "../features/platform-policies/use-platform-policy-editor";
import { createPageMeta } from "../lib/page-meta";
import { platformPolicyDetailPath, routePaths } from "../../shared/routes";

export const meta = createPageMeta(
  "app.platformPolicies.editor.pageTitleEdit",
  "app.platformPolicies.editor.pageMetaDescription",
);

function EditPlatformPolicyContent({ policyId }: { policyId: string }) {
  const navigate = useNavigate();
  const detailHref = platformPolicyDetailPath(policyId);
  const editor = usePlatformPolicyEditor({
    onSaved: (policy) => {
      void navigate(platformPolicyDetailPath(policy.id));
    },
    operations: platformPolicyOperations,
    policyId,
  });

  // The edit route shows the load states of the policy detail view
  // (WEB-PADM-17); the typed failure kind selects Not found. A Retry refetch
  // keeps the load error on screen until it settles (error-recovery).
  const { load } = editor;
  const policyRetry = useRetry(() => load?.refetch() ?? Promise.resolve());
  if (load && (load.isPending || load.isError)) {
    let status: PlatformPolicyLoadStatus = "load-error";
    if (load.isPending && !policyRetry.isRetrying) {
      status = "loading";
    } else if (load.isNotFound) {
      status = "not-found";
    }
    return (
      <PlatformPolicyLoadState
        isRetrying={policyRetry.isRetrying}
        listHref={routePaths.adminPlatformPolicies}
        onNavigate={(href) => {
          void navigate(href);
        }}
        onRetry={policyRetry.retry}
        status={status}
      />
    );
  }
  return (
    <PlatformPolicyFormPage
      {...editor.view}
      cancelHref={detailHref}
      onCancel={() => {
        void navigate(detailHref);
      }}
    />
  );
}

export default function EditPlatformPolicyRoute(): ReactElement {
  const { policyId = "" } = useParams();
  return (
    <RequirePlatformPolicyAdmin>
      <EditPlatformPolicyContent key={policyId} policyId={policyId} />
    </RequirePlatformPolicyAdmin>
  );
}
