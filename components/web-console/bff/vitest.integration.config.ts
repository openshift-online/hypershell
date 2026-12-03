import { defineConfig } from "vitest/config";

// Runs the tests that need a real PostgreSQL server named by
// SESSION_STORE_TEST_DATABASE_URL.
export default defineConfig({
  test: {
    environment: "node",
    fileParallelism: false,
    globals: true,
    hookTimeout: 30_000,
    include: ["test/**/*.integration.test.ts"],
    testTimeout: 30_000,
  },
});
