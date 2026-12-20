// @ts-check
const { defineConfig } = require("@playwright/test");

// Tests start their own Go server on a random port (see e2e/fixtures.js) so
// they can use a throwaway history file and restart the server mid-test.
module.exports = defineConfig({
  testDir: "./e2e",
  timeout: 60_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  reporter: "list",
  use: {
    trace: "retain-on-failure",
    video: "off",
  },
});
