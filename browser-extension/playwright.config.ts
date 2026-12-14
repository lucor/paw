import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  testMatch: "authorization.spec.ts",
  outputDir: "/artifacts/playwright-results",
  workers: 1,
  fullyParallel: false,
  retries: 0,
  timeout: 45_000,
  reporter: [
    [
      "list",
    ],
  ],
  expect: {
    timeout: 5_000,
  },
});
