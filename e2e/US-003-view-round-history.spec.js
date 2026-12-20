// US-003: View round history in the UI.
const { test, expect } = require("./fixtures");
const {
  joinThree,
  closeContexts,
  startRound,
  guessWordAndWaitForEnd,
} = require("./helpers");

test("history panel shows completed rounds and survives reload", async ({
  browser,
  server,
}) => {
  const { contexts, pages, names } = await joinThree(
    browser,
    server.url,
    "HIST1"
  );
  try {
    // Empty state in the lobby.
    await expect(pages[0].locator(".history-card")).toBeVisible();
    await expect(pages[0].locator("#history-list")).toContainText(
      "No rounds played yet"
    );

    const { word, guesserPage, guesserName, artistNames } = await startRound(
      pages,
      names
    );
    // No history is shown for the still-active round.
    await expect(pages[0].locator("#history-list .history-entry")).toHaveCount(
      0
    );

    await guessWordAndWaitForEnd(pages, guesserPage, word);

    for (const page of pages) {
      const entries = page.locator("#history-list .history-entry");
      await expect(entries).toHaveCount(1);
      const entry = entries.first();
      await expect(entry).toContainText("Round 1");
      await expect(entry).toContainText(word);
      await expect(entry).toContainText(guesserName);
      await expect(entry).toContainText(/win/i);
      for (const artist of artistNames) {
        await expect(entry).toContainText(artist);
      }
    }

    // Reloading mid-session auto-reconnects and restores history from state.
    await guesserPage.reload();
    await expect(guesserPage.locator("#game-screen")).toBeVisible();
    const afterReload = guesserPage.locator("#history-list .history-entry");
    await expect(afterReload).toHaveCount(1);
    await expect(afterReload.first()).toContainText(word);
  } finally {
    await closeContexts(contexts);
  }
});
