import { defineConfig, devices } from "@playwright/test";

import { DEV_PORT, FRONTEND_DIR, FRONTEND_HOST, FRONTEND_PORT, UI_BUNDLE, baseURL, devURL } from "./fixtures/env";

// Every run is in Chromium. E2E_BROWSER=firefox or webkit runs the suite in
// that engine instead, after `pnpm exec playwright install --with-deps <name>`.
const ENGINES = {
    chromium: devices["Desktop Chrome"],
    firefox: {
        ...devices["Desktop Firefox"],
        // It has no permission to grant for the clipboard.
        launchOptions: { firefoxUserPrefs: { "dom.events.testing.asyncClipboard": true } },
    },
    webkit: devices["Desktop Safari"],
};
const engine = (process.env.E2E_BROWSER || "chromium") as keyof typeof ENGINES;

const vite = (args: string) => `pnpm exec vite ${args} --mode web`;
const listen = (port: number) => `--host ${FRONTEND_HOST} --port ${port} --strictPort`;

// What serves the web UI is the same for all workers.
const webServer = {
    cwd: FRONTEND_DIR,
    timeout: 90_000,
    reuseExistingServer: false,
    stdout: "ignore",
    stderr: "pipe",
} as const;

// E2E config. globalSetup spawns a backend and an agent for each worker
// (see fixtures/env.ts) and seeds their DBs. The files are shared out among
// the workers; the tests of one file run in order, in one of them.
export default defineConfig({
    testDir: "./specs",
    fullyParallel: false,
    forbidOnly: !!process.env.CI,
    retries: process.env.CI ? 2 : 0,
    workers: 4, // each with a server, an agent and a browser
    reporter: [["html", { open: "never" }], ["list"]],
    timeout: 60_000,
    // Four browsers share the cores: a page may need longer than the 5 s
    // that are the default.
    expect: { timeout: 15_000 },
    use: {
        baseURL,
        // Recording pages and videos of every test took a third of the run.
        // This is enough for most failures; "--trace on" records it all.
        trace: { mode: "retain-on-failure", snapshots: false, screenshots: false },
        screenshot: "only-on-failure",
        // Backend ingress uses a self-signed cert when no real cert is
        // wired up (the docker/dev default). Without this flag the
        // browser blocks every HTTPS fetch the SPA makes to the API.
        ignoreHTTPSErrors: true,
    },
    projects: [
        {
            name: engine,
            // Demos live under specs/_demo/ and are produced via
            // `pnpm run demos` (the dedicated `demo` project). Skip
            // them in the default regression run so a regular test
            // pass doesn't churn out 5 narrated videos.
            testIgnore: ["**/_demo/**"],
            use: ENGINES[engine],
        },
        {
            name: "demo",
            testDir: "./specs/_demo",
            // Demos are narrated recordings, not latency assertions:
            // slowMo below adds 250ms to every action and each spec
            // stages its own pause()s and captions on top, so their
            // runtime is mostly deliberate. 04-terminal-persistence
            // spends ~20s in scripted pauses alone and lands at ~38s
            // idle — inside the 60s the rest of the suite uses, but
            // only just, so it tipped over whenever the full run put
            // the box under load. A timeout here is a "something
            // hung" backstop, and 60s was measuring the pauses.
            timeout: 180_000,
            // Demo specs use *.demo.ts (not *.spec.ts) so the default
            // glob would skip them. Match them explicitly here.
            testMatch: "**/*.demo.ts",
            use: {
                ...devices["Desktop Chrome"],
                viewport: { width: 1440, height: 900 },
                // 250ms slowMo turns "click → wait → type" into
                // something a viewer can follow. Each demo also
                // stages explicit pause()s and captions on top.
                launchOptions: { slowMo: 250 },
                video: { mode: "on", size: { width: 1440, height: 900 } },
                trace: "off",
            },
        },
    ],
    globalSetup: "./global-setup.ts",
    globalTeardown: "./global-teardown.ts",
    webServer: [
        {
            ...webServer,
            // NODE_ENV: see baseURL.
            command: `${vite("build --logLevel error")} --outDir ${UI_BUNDLE} --emptyOutDir && ${vite("preview")} --outDir ${UI_BUNDLE} ${listen(FRONTEND_PORT)}`,
            url: baseURL,
            env: { NODE_ENV: "development" },
        },
        {
            ...webServer,
            command: `${vite("dev")} ${listen(DEV_PORT)}`,
            url: devURL,
            // Without this, Playwright SIGKILLs the dev server's process
            // group and returns at once. Vite holds a per-project lock
            // (node_modules/.vite/lock) keyed on its PID, so a run started
            // straight after saw the dying process still alive and failed
            // with "Found another Vite dev process" (#510). SIGTERM lets
            // Vite shut down and drop its lock, and Playwright waits for
            // the process to close; it falls back to SIGKILL after 10s.
            gracefulShutdown: { signal: "SIGTERM", timeout: 10_000 },
        },
    ],
});
