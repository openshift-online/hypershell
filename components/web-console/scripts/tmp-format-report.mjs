// Temporary CI diagnostic: reports Prettier differences as annotations.
import { readFileSync } from "node:fs";

import * as prettier from "prettier";

const files = [
  "app/adapters/api/platform-policies.test.ts",
  "app/adapters/api/platform-policies.ts",
  "app/application/platform-policies/platform-policy-types.ts",
  "app/features/docs/install-hsctl-page.tsx",
  "app/features/gateways/gateway-detail.stories.tsx",
  "app/features/gateways/gateway-list-state.test.ts",
  "app/features/gateways/gateway-list-state.ts",
  "app/features/platform-policies/fixtures/platform-policy-fixtures.ts",
  "app/features/platform-policies/platform-policies-messages.ts",
  "app/features/platform-policies/platform-policies-page.test.tsx",
  "app/features/platform-policies/platform-policies-page.tsx",
  "app/features/platform-policies/platform-policies.stories.tsx",
  "app/features/platform-policies/platform-policy-detail-page.test.tsx",
  "app/features/platform-policies/platform-policy-detail-page.tsx",
  "app/features/platform-policies/platform-policy-detail.stories.tsx",
  "app/features/platform-policies/platform-policy-list.test.ts",
  "app/features/platform-policies/platform-policy-list.ts",
  "app/features/platform-policies/platform-policy-query-keys.ts",
  "app/features/platform-policies/platform-policy-summary.test.ts",
  "app/features/platform-policies/platform-policy-summary.ts",
  "app/features/platform-policies/platform-policy-url-state.test.ts",
  "app/features/platform-policies/platform-policy-url-state.ts",
  "app/features/platform-service-accounts/platform-service-account-detail-messages.ts",
  "app/features/platform-service-accounts/platform-service-account-detail-page.test.tsx",
  "app/features/platform-service-accounts/platform-service-account-detail-page.tsx",
  "app/features/platform-service-accounts/platform-service-account-detail.stories.tsx",
  "app/features/platform-service-accounts/platform-service-account-gateways-tab.tsx",
  "app/features/platform-service-accounts/platform-service-account-owners-tab.tsx",
  "app/features/platform-service-accounts/platform-service-account-status.test.tsx",
  "app/features/platform-service-accounts/platform-service-account-status.tsx",
  "app/features/platform-service-accounts/platform-service-account-url-state.test.ts",
  "app/features/platform-service-accounts/platform-service-account-url-state.ts",
  "app/features/repository-registrations/repository-registration-url-state.test.ts",
  "app/features/repository-registrations/repository-registration-url-state.ts",
  "app/lib/url-state.test.ts",
  "app/lib/url-state.ts",
  "app/routes/admin-platform-policies.high-volume.test.tsx",
  "app/routes/admin-platform-policies.test.tsx",
  "app/routes/admin-platform-policies.tsx",
  "app/routes/admin-platform-policy.tsx",
  "app/routes/gateway.test.tsx",
  "app/routes/gateway.tsx",
  "app/routes/gateways.test.tsx",
  "app/routes/gateways.tsx",
  "app/routes/platform-service-account.tsx",
  "app/routes/platform-service-accounts.test.tsx",
  "e2e-live/console/user-access.live.spec.ts",
  "locales/en.json",
];

function lcsHunks(a, b) {
  const n = a.length;
  const m = b.length;
  const table = Array.from({ length: n + 1 }, () => new Int32Array(m + 1));
  for (let i = n - 1; i >= 0; i -= 1) {
    for (let j = m - 1; j >= 0; j -= 1) {
      table[i][j] =
        a[i] === b[j]
          ? table[i + 1][j + 1] + 1
          : Math.max(table[i + 1][j], table[i][j + 1]);
    }
  }
  const out = [];
  let i = 0;
  let j = 0;
  while (i < n || j < m) {
    if (i < n && j < m && a[i] === b[j]) {
      i += 1;
      j += 1;
    } else if (j < m && (i === n || table[i][j + 1] >= table[i + 1][j])) {
      out.push(`L${String(i + 1)} + ${b[j]}`);
      j += 1;
    } else {
      out.push(`L${String(i + 1)} - ${a[i]}`);
      i += 1;
    }
  }
  return out;
}

for (const file of files) {
  const source = readFileSync(file, "utf8");
  const options = (await prettier.resolveConfig(file)) ?? {};
  const formatted = await prettier.format(source, {
    ...options,
    filepath: file,
  });
  if (formatted !== source) {
    const lines = lcsHunks(source.split("\n"), formatted.split("\n"));
    const message = lines.slice(0, 120).join("\n");
    const encoded = message
      .replaceAll("%", "%25")
      .replaceAll("\r", "%0D")
      .replaceAll("\n", "%0A");
    console.log(`::error file=components/web-console/${file}::${encoded}`);
  }
}
console.log("prettier report done");
