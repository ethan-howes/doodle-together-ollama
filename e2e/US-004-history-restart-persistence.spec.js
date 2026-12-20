// US-004: End-to-end coverage of round-history persistence across restart.
const { test, expect } = require("./fixtures");
const {
  joinPlayer,
  joinThree,
  closeContexts,
  startRound,
  guessWordAndWaitForEnd,
} = require("./helpers");

test("round history survives a server restart", async ({ browser, server }) => {
  const { contexts, pages, names } = await joinThree(
    browser,
    server.url,
    "HIST2"
  );
  try {
    const { word, guesserPage } = await startRound(pages, names);
    await guessWordAndWaitForEnd(pages, guesserPage, word);
    await expect(pages[0].locator("#history-list .history-entry")).toHaveCount(
      1
    );

    const restarted = await server.restart();

    // Reconnecting clients see the fresh lobby with restored history.
    for (const page of pages) {
      await expect(page.locator("#role-badge")).toHaveText("Lobby", {
        timeout: 20_000,
      });
      await expect(page.locator("#history-list .history-entry")).toHaveCount(1);
      const entry = page.locator("#history-list .history-entry").first();
      await expect(entry).toContainText("Round 1");
      await expect(entry).toContainText(word);
    }

    // A brand-new player joining the same room after restart also sees it.
    const freshContext = await browser.newContext();
    try {
      const freshPage = await freshContext.newPage();
      await joinPlayer(freshPage, restarted.url, "HIST2", "dave");
      await expect(
        freshPage.locator("#history-list .history-entry")
      ).toHaveCount(1);
      await expect(
        freshPage.locator("#history-list .history-entry").first()
      ).toContainText(word);
    } finally {
      await freshContext.close();
    }
  } finally {
    await closeContexts(contexts);
  }
});
