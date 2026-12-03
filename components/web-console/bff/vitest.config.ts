import { configDefaults, defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    environment: "node",
    // Integration tests need PostgreSQL; run them with `test:integration`.
    exclude: [...configDefaults.exclude, "**/*.integration.test.ts"],
    globals: true,
  },
});
