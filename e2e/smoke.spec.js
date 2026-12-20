// Smoke test for the e2e harness: the server starts, serves the join screen,
// and accepts three players into a lobby.
const { test, expect } = require("@playwright/test");
const { startServer } = require("./fixtures");

test("server starts and three players can join a lobby", async ({ browser }) => {
  const server = await startServer();
  try {
    const contexts = await Promise.all(
      ["alice", "bob", "carol"].map(() => browser.newContext())
    );
    try {
      const pages = await Promise.all(contexts.map((c) => c.newPage()));
      for (let i = 0; i < pages.length; i++) {
        const page = pages[i];
        await page.goto(server.url);
        await page.fill("#room-input", "SMOKE1");
        await page.fill("#name-input", ["alice", "bob", "carol"][i]);
        await page.click("#join-form button[type=submit]");
        await expect(page.locator("#game-screen")).toBeVisible();
        await expect(page.locator("#room-code")).toHaveText("SMOKE1");
      }
      await expect(pages[0].locator("#players-list .player-row")).toHaveCount(3);
    } finally {
      await Promise.all(contexts.map((c) => c.close()));
    }
  } finally {
    await server.stop();
  }
});
