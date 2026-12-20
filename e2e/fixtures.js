// Shared Playwright fixtures for Doodle Together e2e tests.
//
// Each test gets its own Go server process, temp directory, and history file.
// The server fixture supports restarting in place with the same data file so
// persistence across a process restart can be tested; stop() always stops the
// current process, including one created by restart().
const { test: baseTest, expect } = require("@playwright/test");
const { spawn } = require("node:child_process");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");

const ROOT = path.resolve(__dirname, "..");
const BIN = path.join(os.tmpdir(), `doodle-e2e-server-${process.pid}`);

let buildPromise = null;

function buildServer() {
  if (!buildPromise) {
    buildPromise = new Promise((resolve, reject) => {
      const child = spawn("go", ["build", "-o", BIN, "./cmd/server"], {
        cwd: ROOT,
        stdio: ["ignore", "pipe", "pipe"],
      });
      let stderr = "";
      child.stderr.on("data", (d) => {
        stderr += d.toString();
      });
      child.on("error", reject);
      child.on("exit", (code) => {
        if (code === 0) resolve(BIN);
        else reject(new Error(`go build failed (${code}): ${stderr}`));
      });
    });
  }
  return buildPromise;
}

function freePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.once("error", reject);
    srv.listen(0, "127.0.0.1", () => {
      const { port } = srv.address();
      srv.close(() => resolve(port));
    });
  });
}

async function waitForHealth(url, child, getLogs) {
  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      throw new Error(`server exited early: ${getLogs()}`);
    }
    try {
      const res = await fetch(`${url}/healthz`);
      if (res.ok) return;
    } catch (_) {
      /* not ready yet */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`server did not become healthy: ${getLogs()}`);
}

/**
 * Start a server process. If dataFile is provided, pass it via -data.
 * @param {{dataFile?: string, port?: number}} opts
 */
async function startServer(opts = {}) {
  await buildServer();
  const port = opts.port || (await freePort());
  const url = `http://127.0.0.1:${port}`;
  let child = null;
  let logs = "";

  const launch = async () => {
    logs = "";
    const args = [
      "-addr",
      `127.0.0.1:${port}`,
      "-round",
      "20s",
      "-intermission",
      "30s",
    ];
    if (opts.dataFile) args.push("-data", opts.dataFile);

    const proc = spawn(BIN, args, {
      cwd: ROOT,
      stdio: ["ignore", "pipe", "pipe"],
    });
    child = proc;
    const onData = (d) => {
      logs += d.toString();
    };
    proc.stdout.on("data", onData);
    proc.stderr.on("data", onData);
    await waitForHealth(url, proc, () => logs);
  };

  const handle = {
    url,
    port,
    dataFile: opts.dataFile,
    logs: () => logs,
    async stop() {
      const proc = child;
      child = null;
      if (!proc || proc.exitCode !== null || proc.signalCode !== null) return;
      await new Promise((resolve) => {
        const timer = setTimeout(() => {
          if (proc.exitCode === null) proc.kill("SIGKILL");
        }, 3000);
        timer.unref();
        proc.once("exit", () => {
          clearTimeout(timer);
          resolve();
        });
        proc.kill("SIGTERM");
      });
    },
    async restart() {
      await handle.stop();
      await launch();
      return handle;
    },
  };

  await launch();
  return handle;
}

const test = baseTest.extend({
  server: async ({}, use) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "doodle-e2e-"));
    const dataFile = path.join(dir, "history.json");
    const server = await startServer({ dataFile });
    try {
      await use(server);
    } finally {
      await server.stop();
      fs.rmSync(dir, { recursive: true, force: true });
    }
  },
});

module.exports = { test, expect, startServer };
