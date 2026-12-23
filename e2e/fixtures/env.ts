import { mkdtempSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";

// Centralised env constants used by globalSetup, globalTeardown, the
// Playwright config, and the spec files. Single source of truth so
// changing a port or path doesn't ripple through six files.

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

// __dirname here resolves to <repo>/e2e/fixtures/, so two levels up is repo root.
export const REPO_ROOT = path.resolve(__dirname, "..", "..");
export const FRONTEND_DIR = path.resolve(REPO_ROOT, "desktop", "frontend");
export const E2E_DIR = path.resolve(REPO_ROOT, "e2e");
export const SCREENSHOT_DIR = path.resolve(REPO_ROOT, "docs", "screenshots");
export const ZH_SCREENSHOT_DIR = path.resolve(REPO_ROOT, "docs", "zh", "screenshots");
export const SERVER_BINARY = path.resolve(REPO_ROOT, "build", "platypus-server");
export const AGENT_BINARY = path.resolve(REPO_ROOT, "build", "platypus-agent");
export const UI_BUNDLE = path.resolve(REPO_ROOT, "build", "e2e-ui");

// Every Playwright worker has a stack of its own: a server with its data
// and one agent, which global-setup starts. Tests in different workers so
// never see each other's data. Playwright numbers the workers; a worker that
// takes over after a failure has the number of the one before it.
export const STACK = Number(process.env.TEST_PARALLEL_INDEX ?? 0);

/** What global-setup hands to the tests of a stack, as PLATYPUS_E2E_…. */
export type StackEnv = Record<string, string>;
export const stackEnvs = (): StackEnv[] => JSON.parse(process.env.PLATYPUS_E2E_STACKS ?? "[]") as StackEnv[];
Object.assign(process.env, stackEnvs()[STACK]);

export const BACKEND_HOST = "127.0.0.1";
export const backendPort = (stack: number) => 7332 + stack;
export const BACKEND_PORT = backendPort(STACK);
export const FRONTEND_HOST = "127.0.0.1";
export const FRONTEND_PORT = 5173;
export const DEV_PORT = 5174;

// Seeded admin credentials. Specs log in via the UI with these.
export const ADMIN_USERNAME = "admin";
export const ADMIN_PASSWORD = "admin12345";

export const MESH_PSK = "e2e-mesh-psk-must-be-32-chars-long!!";
export const MESH_PSK_FILENAME = "mesh.psk";

// Two seeded projects.
export const SEEDED_PROJECTS = [
    { slug: "default", name: "Default" },
    { slug: "staging", name: "Staging" },
] as const;

// The web UI, bundled, with React's development build in it: that one
// reports mistakes on the console, which fixtures/test.ts turns into failures.
export const baseURL = `http://${FRONTEND_HOST}:${FRONTEND_PORT}`;
// The same from vite's dev server, for the tests that need its modules.
export const devURL = `http://${FRONTEND_HOST}:${DEV_PORT}`;
// Backend ingress is HTTPS with a self-signed cert. Node-side fetches
// skip verification via NODE_TLS_REJECT_UNAUTHORIZED=0 (set in
// global-setup); browser-side fetches tolerate it via
// playwright.config.ts' ignoreHTTPSErrors.
export const serverURL = (stack: number) => `https://${BACKEND_HOST}:${backendPort(stack)}`;
export const backendURL = serverURL(STACK);

// makeTmpdir creates a unique temp directory used by the test run for
// the temp config + SQLite + backend logs. The returned path is in the
// stack's PLATYPUS_E2E_TMPDIR so globalTeardown can clean up.
export function makeTmpdir(): string {
    return mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-"));
}

// The baseline agent's host row, published by globalSetup.
//
// Specs used to reach a host by clicking `tbody tr` .first() in the
// fleet table. That is only correct while exactly one host exists.
// 22-recording-playback spawns its own agent per test, and when that
// process is killed the host row stays — there is no delete-host API —
// so later specs could click a row whose agent is gone. Worse, only
// the baseline agent has the file/process system plugins installed, so
// even a *live* spawned agent answers /fs/list with a 502.
//
// That is what made 40-files-chrome-contract pass alone and fail in a
// full run: it is ordered after 22.
export const BASELINE_HOST_ID = process.env.PLATYPUS_E2E_BASELINE_HOST_ID ?? "";
export const BASELINE_AGENT_ID = process.env.PLATYPUS_E2E_BASELINE_AGENT_ID ?? "";
