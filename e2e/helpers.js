// Helpers shared by the Doodle Together Playwright specs.
const { expect } = require("@playwright/test");

async function joinPlayer(page, url, room, name) {
  await page.goto(url);
  await page.fill("#room-input", room);
  await page.fill("#name-input", name);
  await page.click("#join-form button[type=submit]");
  await expect(page.locator("#game-screen")).toBeVisible();
  await expect(page.locator("#room-code")).toHaveText(room);
}

async function joinThree(browser, url, room, names = ["alice", "bob", "carol"]) {
  const contexts = await Promise.all(names.map(() => browser.newContext()));
  const pages = [];
  try {
    for (let i = 0; i < names.length; i++) {
      const page = await contexts[i].newPage();
      pages.push(page);
      await joinPlayer(page, url, room, names[i]);
    }
    for (const page of pages) {
      await expect(page.locator("#players-list .player-row")).toHaveCount(
        names.length
      );
    }
    await expect(pages[0].locator("#start-btn")).toBeVisible();
  } catch (err) {
    await Promise.all(contexts.map((c) => c.close().catch(() => {})));
    throw err;
  }
  return { contexts, pages, names };
}

async function closeContexts(contexts) {
  await Promise.all(contexts.map((c) => c.close().catch(() => {})));
}

// Starts the game from page 0, waits for roles to be assigned, and returns the
// secret word (from an artist page) plus the guesser's page and name.
async function startRound(pages, names) {
  await pages[0].click("#start-btn");
  let word = "";
  let guesserPage = null;
  let guesserName = "";
  const artistNames = [];
  for (let i = 0; i < pages.length; i++) {
    const badge = pages[i].locator("#role-badge");
    await expect(badge).toHaveText(/^(Artist|Guesser)$/);
    const role = (await badge.textContent()).trim();
    if (role === "Artist") {
      const wordEl = pages[i].locator("#word-display");
      await expect(wordEl).toBeVisible();
      const w = (await wordEl.textContent()).trim();
      if (w) word = w;
      artistNames.push(names[i]);
    } else {
      guesserPage = pages[i];
      guesserName = names[i];
      await expect(pages[i].locator("#word-display")).toContainText("hidden");
    }
  }
  if (!word) throw new Error("could not read the secret word from an artist page");
  if (!guesserPage) throw new Error("could not find the guesser page");
  return { word, guesserPage, guesserName, artistNames };
}

async function guessWordAndWaitForEnd(pages, guesserPage, word) {
  await guesserPage.fill("#guess-input", word);
  await guesserPage.click("#guess-btn");
  for (const page of pages) {
    await expect(page.locator("#round-overlay")).toBeVisible();
    await expect(page.locator("#overlay-title")).toHaveText("Correct guess!");
  }
}

module.exports = {
  joinPlayer,
  joinThree,
  closeContexts,
  startRound,
  guessWordAndWaitForEnd,
};
