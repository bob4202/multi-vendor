import { defineConfig, devices } from "@playwright/test"

// Browser tests. Run them with `make e2e`: it starts a throwaway database,
// the API and this app (see scripts/e2e.sh). Tests share one database, so
// they run one at a time.
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  // The payment worker runs every 15 s, so a charge can take a while.
  timeout: 90_000,
  expect: { timeout: 30_000 },
  reporter: process.env.CI ? "github" : "list",
  use: {
    baseURL: process.env.E2E_BASE_URL ?? "http://localhost:3100",
    trace: "retain-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
})
