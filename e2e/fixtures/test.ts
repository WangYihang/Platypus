import { type BrowserContext, ConsoleMessage, test as base, expect } from "@playwright/test";

import { backendURL } from "./env";

// Shared test base that attaches a console watcher to every page. Any
// browser console.error / console.warn or uncaught page error during
// the test fails it at teardown — so silent UI regressions (e.g. the
// "useGlobalTerminal outside provider" throw that Error Boundary
// caught but still logged) can't slip past a green assertion pass.
//
// Swap the `@playwright/test` import for this file in every spec.

interface Capture {
    type: string;
    text: string;
    location?: string;
}

// Known-benign messages we deliberately let through. Keep tiny; prefer
// fixing the root cause over silencing. Each entry needs a comment
// explaining WHY it's acceptable.
const IGNORE_PATTERNS: RegExp[] = [
    // React DevTools install hint — always logged in dev mode, never
    // actionable. https://reactjs.org/link/react-devtools
    /Download the React DevTools/i,
    // Vite HMR handshake & plugin chatter — only surfaces in dev mode
    // and is not actionable in tests.
    /\[vite\]/i,
    // Chromium logs every failed network request as a console "error"
    // (`Failed to load resource: net::ERR_…`). Tests that deliberately
    // probe an unreachable URL (e.g. the onboarding probe-error spec)
    // would otherwise trip the watcher even though the app handled
    // the failure correctly. The matching `(net::|ERR_|Failed to load
    // resource)` patterns are scoped tightly to chromium's
    // network-stack logs, not app console output.
    /Failed to load resource: net::/i,
    // Firefox and WebKit say more when a test leaves a page that is still
    // loading: about its code, its requests and what it had fetched early.
    /Loading failed for the module with source|Importing a module script failed|error loading dynamically imported module/,
    /due to access control checks|Load request cancelled|was preloaded using link preload but not used/,
    // Their words for net::ERR_, and advice about sticky headers.
    /scroll-linked positioning effect|downloadable font: download failed|CORS request did not succeed|Could not connect to |Peer failed to perform TLS handshake|failed: Error receiving data|wss:\S+ was interrupted while|execution of microtasks on this page was reordered/,
];

function formatMsg(msg: ConsoleMessage): Capture {
    return {
        type: msg.type(),
        text: msg.text(),
        location: msg.location()?.url,
    };
}

// Chromium also logs the answers to a wrong password or secret. Only
// these routes: a 401 anywhere else is a lost session.
function isRefusedCredential(m: Capture): boolean {
    return (
        (/status of 401/.test(m.text) && /\/api\/v1\/auth\/(login|bootstrap)$/.test(m.location ?? "")) ||
        (/status of 403/.test(m.text) && !!m.location?.endsWith("/api/v1/auth/password")) ||
        isAskedForProof(m)
    );
}

// The server wants the password once more; asking is how the page finds out.
function isAskedForProof(m: Capture): boolean {
    return /status of 403/.test(m.text) && /\/api\/v1\/(admin\/backup\/file(\/link)?|users(\/[^/]+(\/(second-factor\/remove|passkeys\/remove|password-link))?)?|account-links|projects\/[^/]+\/members|account\/confirm|account\/second-factor\/(remove|recovery-codes)|account\/passkeys\/(new|[^/]+\/remove)|account\/(pat(\/[^/]+(\/secret)?)?|cli-codes|terminal-codes)|admin\/(roles|alert_channels)\/[^/]+)$/.test(m.location ?? "");
}

// The logins are not a viewer's to read; asking is how the page finds out.
function isRefusedView(m: Capture): boolean {
    return /status of 403/.test(m.text) && /\/auth-events\/(summary$|search\?)/.test(m.location ?? "");
}

// WebKit says so where a page finds that a chosen file is gone.
function isGoneFile(m: Capture): boolean {
    return m.text === "Failed to load resource" && !!m.location?.startsWith("blob:");
}

// Adding a member by a name no user has.
function isUnknownMember(m: Capture): boolean {
    return /status of 400/.test(m.text) && !!m.location?.endsWith("/members");
}

// A backup check with a path that the server takes back.
function isRefusedBackupCheck(m: Capture): boolean {
    return /status of 400/.test(m.text) && !!m.location?.endsWith("/inventory/backup-checks");
}

// The server checks the settings of a plugin; the form shows what does not fit.
function isRefusedSettings(m: Capture): boolean {
    return /status of 400/.test(m.text) && /\/plugins\/[^/]+\/settings$/.test(m.location ?? "");
}

// Whether an upload would replace a file; asking is how the page finds out.
function isUploadQuestion(m: Capture): boolean {
    return (
        (/status of 404/.test(m.text) && /\/fs\/stat\?/.test(m.location ?? "")) ||
        (/status of 409/.test(m.text) && !!m.location?.endsWith("/fs/uploads"))
    );
}

// Whether stopping a container deletes it; asking is how the page finds out.
function isStopQuestion(m: Capture): boolean {
    return /status of 409/.test(m.text) && /\/containers\/[0-9a-f]+\/stop$/.test(m.location ?? "");
}

// Whether a terminal that others could look on at is still there, while the server stops and starts.
function isEndedShare(m: Capture): boolean {
    return /WebSocket connection to '\S+\/shared\/[^/]+\/owner\/ws' failed: .*(\b404|Connection closed before receiving a handshake response)$/.test(m.text);
}

// The tries to come back to a terminal while the line is cut; the browser logs each.
function isWayBack(m: Capture): boolean {
    return /WebSocket connection to '\S+\/terminals\/[^/]+\/ws\?\S+' failed: .*net::ERR_/.test(m.text);
}

// Whether the recording has a link to its bucket; there is none on local disk.
function isRecordingOnDisk(m: Capture): boolean {
    return /status of 404/.test(m.text) && /\/recordings\/[^/]+\/download_url$/.test(m.location ?? "");
}

// An upload, a download or an archive that goes on, asked for before the agent is back.
function isTransferWaiting(m: Capture): boolean {
    return /status of 404/.test(m.text) && /\/fs\/(archive$|uploads\/[^/]+$|read\?.*&offset=0&length=0$)/.test(m.location ?? "");
}

// The checks of a Windows host whose agent is too old for them; the page then
// says so, and that nobody has scanned the host.
function isTooOldForChecks(m: Capture): boolean {
    return (
        (/status of 409/.test(m.text) && !!m.location?.endsWith("/security-checks")) ||
        (/status of 404/.test(m.text) && !!m.location?.endsWith("/security-scan"))
    );
}

// The page asks a host whose agent ends in that moment.
function isEndedAgent(m: Capture): boolean {
    return /status of (404|502)/.test(m.text) && !!m.location?.endsWith("/sysinfo");
}

/** The IDs of hosts, or of their agents, that a test deletes while their page is open: the page may
 *  hear of it, and ask for the host again, before it leaves. */
export const deletedHosts = new Set<string>();

function isDeletedHost(m: Capture): boolean {
    return /status of 404/.test(m.text) && deletedHosts.has(m.location?.match(/\/(?:hosts|agents)\/([\w-]+)(\/(sessions|plugins|plugin_reports))?$/)?.[1] ?? "");
}

// A first password that the server refuses, as people try common ones.
function isRefusedPassword(m: Capture): boolean {
    return /status of 400/.test(m.text) && !!m.location?.endsWith("/auth/bootstrap");
}

function isIgnored(m: Capture): boolean {
    return isRefusedPassword(m) || isRecordingOnDisk(m) || isEndedShare(m) || isWayBack(m) || isDeletedHost(m) || isEndedAgent(m) || isTooOldForChecks(m) || isUploadQuestion(m) || isStopQuestion(m) || isGoneFile(m) || isTransferWaiting(m) || isUnknownMember(m) || isRefusedBackupCheck(m) || isRefusedSettings(m) || isRefusedCredential(m) || isRefusedView(m) || IGNORE_PATTERNS.some((re) => re.test(m.text));
}

/** Lets the page read and write the clipboard, as each engine wants it. */
export async function allowClipboard(context: BrowserContext, browserName: string) {
    if (browserName === "firefox") return;
    await context.grantPermissions(["clipboard-read", ...(browserName === "chromium" ? ["clipboard-write"] : [])]);
}

/** Ends the terminals of the admin, which go on without the page of the test that opened them. */
async function endTerminals() {
    const headers = { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` };
    const r = await fetch(`${backendURL}/api/v1/terminals`, { headers }).catch(() => undefined); // a test may have stopped the server
    if (!r?.ok) return;
    const { terminals } = (await r.json()) as { terminals: { id: string; project_id: string }[] };
    await Promise.all(terminals.map((t) => fetch(`${backendURL}/api/v1/projects/${t.project_id}/terminals/${t.id}`, { method: "DELETE", headers })));
}

export const test = base.extend<{ quietConsole: void; noTerminals: void }>({
    noTerminals: [
        async ({}, use) => {
            await endTerminals();
            await use();
        },
        { auto: true },
    ],
    quietConsole: [
        async ({ page }, use, testInfo) => {
            const captured: Capture[] = [];

            page.on("console", (msg) => {
                const level = msg.type();
                if (level !== "error" && level !== "warning") return;
                captured.push(formatMsg(msg));
            });
            page.on("pageerror", (err) => {
                captured.push({
                    type: "pageerror",
                    text: `${err.name}: ${err.message}`,
                });
            });

            await use();

            const noise = captured.filter((m) => !isIgnored(m));
            if (noise.length > 0) {
                const lines = noise.map(
                    (m) => `  [${m.type}] ${m.text}${m.location ? ` (${m.location})` : ""}`,
                );
                testInfo.annotations.push({
                    type: "console-noise",
                    description: lines.join("\n"),
                });
                throw new Error(
                    `Browser emitted ${noise.length} console error/warning:\n${lines.join("\n")}`,
                );
            }
        },
        { auto: true },
    ],
});

export { expect };
