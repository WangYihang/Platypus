import { ChildProcess, spawn } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import * as path from "node:path";

// Backend ingress serves a self-signed TLS cert on dev / first-boot.
// Node's built-in fetch refuses those by default; since this is the
// e2e harness we explicitly opt out of verification for the whole
// process. The browser-side equivalent lives in playwright.config.ts
// (`use: { ignoreHTTPSErrors: true }`).
process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";

import {
    ADMIN_PASSWORD,
    ADMIN_USERNAME,
    AGENT_BINARY,
    BACKEND_HOST,
    BACKEND_PORT,
    MESH_PSK,
    MESH_PSK_FILENAME,
    REPO_ROOT,
    SEEDED_PROJECTS,
    SERVER_BINARY,
    backendURL,
    makeTmpdir,
} from "./fixtures/env";
import { bootstrapAdmin, createProject, listProjects, waitForBackend } from "./fixtures/api";

// globalSetup is the once-per-run bootstrapper. It:
//   1. asserts the backend + agent binaries exist (build them via
//      `task build -- ts go`; the server must embed the web UI)
//   2. spawns ./build/platypus-server with a freshly-written temp
//      config that points at a temp SQLite file
//   3. captures the bootstrap secret from stdout
//   4. waits for the REST API to respond
//   5. POSTs /auth/bootstrap to create the admin user
//   6. POSTs /projects to seed the "staging" project (the "default"
//      project is auto-seeded by the server on first boot)
//
// Outputs (via process.env) consumed by the rest of the run:
//   PLATYPUS_E2E_TMPDIR   temp dir holding config + db; teardown removes it
//   PLATYPUS_E2E_PID      backend PID; teardown SIGKILLs
//   PLATYPUS_E2E_PROJECTS JSON of seeded projects { slug, id }
//   PLATYPUS_E2E_ADMIN_TOKEN a fresh JWT access token for spec-side API calls
//   PLATYPUS_E2E_BASELINE_HOST_ID  host row of the baseline agent
//   PLATYPUS_E2E_BASELINE_AGENT_ID agent id of the baseline agent
//
// Baseline agent + per-session-fixtures are deliberately not started
// here — they now require PAT-based enrollment against the project
// CA, which is a larger rewrite landing in a follow-up commit. Specs
// that need live sessions spawn their own agents via fixtures/agent.ts.
//
// Frontend lifecycle is Playwright's webServer (see playwright.config.ts)
// — no double-managing.
export default async function globalSetup() {
    if (!existsSync(SERVER_BINARY)) {
        throw new Error(
            [
                `Backend binary not found at ${SERVER_BINARY}.`,
                "Build it first:",
                "    cd <repo-root> && scripts/task build -- ts go",
                "Then re-run the e2e suite.",
            ].join("\n"),
        );
    }
    if (!existsSync(AGENT_BINARY)) {
        throw new Error(
            [
                `Agent binary not found at ${AGENT_BINARY}.`,
                "Build it first:",
                "    cd <repo-root> && scripts/task build -- ts go",
                "Then re-run the e2e suite.",
            ].join("\n"),
        );
    }

    const tmpdir = makeTmpdir();
    process.env.PLATYPUS_E2E_TMPDIR = tmpdir;

    // Mesh PSK lives at <data-dir>/mesh.psk; presence of that file is
    // what enables the mesh subsystem at server boot. Drop it now so
    // agents enrolled later can look it up via the same convention.
    writeFileSync(path.join(tmpdir, MESH_PSK_FILENAME), MESH_PSK, "utf8");

    // Server config switched to env / flag inputs in ec0af4d (kong;
    // YAML and viper retired). The full surface lives in
    // internal/utils/config/config.go; we set the three required
    // bootstrap inputs and leave the rest at defaults:
    //
    //   PLATYPUS_EXTERNAL_ADDR — agent-facing; drives TLS cert SAN
    //   PLATYPUS_LISTEN        — bind address (defaults to 0.0.0.0:port,
    //                             but we pin it to 127.0.0.1 so the e2e
    //                             box doesn't expose the port to the LAN)
    //   PLATYPUS_DATA_DIR      — persistent state root (db, recordings,
    //                             ca.kek, mesh.psk, bootstrap.secret …)
    //   PLATYPUS_DEV           — opts into the on-disk KEK fallback so
    //                             we don't have to mint and feed a real
    //                             one into PLATYPUS_CA_KEK
    const backend = spawn(SERVER_BINARY, [], {
        cwd: tmpdir,
        stdio: ["ignore", "pipe", "pipe"],
        env: {
            ...process.env,
            PLATYPUS_EXTERNAL_ADDR: `${BACKEND_HOST}:${BACKEND_PORT}`,
            PLATYPUS_LISTEN: `${BACKEND_HOST}:${BACKEND_PORT}`,
            PLATYPUS_DATA_DIR: tmpdir,
            PLATYPUS_DEV: "1",
        },
    });
    process.env.PLATYPUS_E2E_PID = String(backend.pid);

    // Safety net: if globalSetup or any spec throws and Node exits before
    // globalTeardown runs, still SIGKILL the backend. Stdin is "ignore"
    // so the interactive "Exit? Y/N" prompt would loop forever otherwise.
    const reaper = () => {
        try {
            if (backend.pid) process.kill(backend.pid, "SIGKILL");
        } catch {
            /* already gone */
        }
    };
    process.once("exit", reaper);
    process.once("SIGINT", reaper);
    process.once("SIGTERM", reaper);

    let backendBuf = "";
    let bootstrapSecret = "";
    const secretRegex = /(?:API bootstrap secret:|["']bootstrap_secret["']:\s*["'])([0-9a-f]+)/i;

    // The Go server writes the bootstrap secret via the platypus log
    // package which routes through os.Stderr (with a timestamp prefix);
    // other lines also come on stderr. Scan both streams just in case.
    const onChunk = (s: string) => {
        backendBuf += s;
        if (!bootstrapSecret) {
            const m = backendBuf.match(secretRegex);
            if (m) bootstrapSecret = m[1];
        }
    };
    backend.stdout?.on("data", (chunk: Buffer) => {
        const s = chunk.toString();
        onChunk(s);
        if (process.env.E2E_VERBOSE_BACKEND) process.stdout.write(`[backend] ${s}`);
    });
    backend.stderr?.on("data", (chunk: Buffer) => {
        const s = chunk.toString();
        onChunk(s);
        if (process.env.E2E_VERBOSE_BACKEND) process.stderr.write(`[backend!] ${s}`);
    });
    backend.once("exit", (code) => {
        if (!backend.killed) {
            console.error(`[e2e] platypus-server exited unexpectedly (code=${code})`);
            console.error(backendBuf);
        }
    });

    // Wait for the backend to print the secret OR to start serving.
    // The secret line lands almost immediately at startup; serving
    // takes a beat longer. Wait for both.
    await waitForBackend(backendURL, 30_000);
    await assertEmbeddedUI(backendURL);

    // After /auth/login starts answering, the secret should be readable.
    // Preferred path: <data-dir>/bootstrap.secret, written 0600 on first
    // boot when the users table is empty (cmd/platypus-server/main.go).
    // Fallback: scan stdout for a legacy "bootstrap_secret":"<hex>" line
    // in case we're running against an older binary.
    const bootstrapSecretFile = path.join(tmpdir, "bootstrap.secret");
    const secretDeadline = Date.now() + 5_000;
    while (!bootstrapSecret && Date.now() < secretDeadline) {
        if (existsSync(bootstrapSecretFile)) {
            bootstrapSecret = readFileSync(bootstrapSecretFile, "utf8").trim();
            break;
        }
        const m = backendBuf.match(secretRegex);
        if (m) {
            bootstrapSecret = m[1];
            break;
        }
        await new Promise((r) => setTimeout(r, 100));
    }
    if (!bootstrapSecret) {
        throw new Error(
            `could not read bootstrap secret from ${bootstrapSecretFile} ` +
                "or backend stdout. Set E2E_VERBOSE_BACKEND=1 and re-run to inspect output.",
        );
    }

    // Seed: bootstrap admin → login → create projects + a listener.
    const auth = await bootstrapAdmin(backendURL, {
        secret: bootstrapSecret,
        username: ADMIN_USERNAME,
        password: ADMIN_PASSWORD,
    });

    // Bootstrap auto-seeds a "Default" project (handler_auth_v1.go),
    // so we look that one up by slug and only create the extras.
    const existing = await listProjects(backendURL, auth.access_token);
    const seeded: Array<{ slug: string; id: string }> = [];
    for (const p of SEEDED_PROJECTS) {
        const found = existing.find((x) => x.slug === p.slug);
        if (found) {
            seeded.push({ slug: found.slug, id: found.id });
        } else {
            const created = await createProject(
                backendURL,
                auth.access_token,
                p.name,
                p.slug,
            );
            seeded.push({ slug: created.slug, id: created.id });
        }
    }
    process.env.PLATYPUS_E2E_PROJECTS = JSON.stringify(seeded);

    // Reuse the bootstrap's access_token for spec-side API calls.
    // Calling /auth/login back-to-back can race the refresh-token
    // persist (500 "persist refresh") under the same DB.
    process.env.PLATYPUS_E2E_ADMIN_TOKEN = auth.access_token;

    // Disable the admin-gated host approval globally for the e2e
    // run. Without this, agents enrolling via the baseline PAT land
    // in `pending` and the link handler returns 425 ("awaiting
    // admin approval") for every WS upgrade — sessions never start,
    // FilesTab / Terminal / etc. show the "No live session"
    // placeholder, and ~10 specs that treat "the agent is online"
    // as a precondition fail with a 15-second visibility timeout.
    // Approval-flow itself is exercised by the dedicated approval
    // specs (which start their own agent + admin and exercise the
    // approve / reject buttons).
    await updateGlobalSetting(
        backendURL,
        auth.access_token,
        "enrollment.require_approval",
        false,
    );

    // Spawn one baseline agent for the "default" project. Specs that
    // need "an agent is online" assert on host rows directly rather
    // than spawning their own per-test agent; multiple agents on the
    // same machine would collide on the hosts.(project_id, fingerprint)
    // UNIQUE constraint (every agent binary picks up the same
    // os.Hostname() / machine-id, so fingerprints match). Single
    // shared fixture sidesteps that without needing a machine-id CLI
    // flag on the agent.
    const defaultProject = seeded.find((p) => p.slug === "default");
    if (!defaultProject) {
        throw new Error("globalSetup: default project missing after seeding");
    }
    await startBaselineAgent(tmpdir, defaultProject.id, auth.access_token);
}

// assertEmbeddedUI fails the run up front when the server binary was
// built without the web UI (`task build -- go` alone). The server then
// serves internal/webui/stub.html at /, and 22-recording-playback's
// "prod (embedded)" variant timed out after a minute waiting for a
// login form that the stub page does not have (#510).
async function assertEmbeddedUI(serverURL: string): Promise<void> {
    const html = await (await fetch(`${serverURL}/`)).text();
    if (!html.includes('id="root"')) {
        throw new Error(
            [
                `${SERVER_BINARY} does not embed the web UI (GET / served the stub page).`,
                "Build the UI bundle into it first:",
                "    cd <repo-root> && scripts/task build -- ts go",
                "Then re-run the e2e suite.",
            ].join("\n"),
        );
    }
}

async function updateGlobalSetting(
    serverURL: string,
    adminToken: string,
    key: string,
    value: unknown,
): Promise<void> {
    const r = await fetch(
        `${serverURL}/api/v1/admin/settings/${encodeURIComponent(key)}`,
        {
            method: "PUT",
            headers: {
                "Content-Type": "application/json",
                Authorization: `Bearer ${adminToken}`,
            },
            body: JSON.stringify({ value }),
        },
    );
    if (!r.ok) {
        throw new Error(
            `globalSetup: PUT /admin/settings/${key} → ${r.status} ${r.statusText}`,
        );
    }
}

async function startBaselineAgent(
    tmpdir: string,
    projectID: string,
    adminToken: string,
): Promise<void> {
    // The admin-gated approval policy is disabled globally above
    // (`enrollment.require_approval = false`), so the baseline agent
    // lands directly in `approved` once it redeems this PAT. We
    // don't need a per-token auto_approve flag.
    const patResp = (await (
        await fetch(`${backendURL}/api/v1/projects/${projectID}/pat-tokens`, {
            method: "POST",
            headers: {
                "Content-Type": "application/json",
                Authorization: `Bearer ${adminToken}`,
            },
            body: JSON.stringify({
                description: "e2e-baseline",
                ttl_seconds: 3600,
                max_uses: 100,
            }),
        })
    ).json()) as { token: string };
    // Server link key + extra TLS CA, exactly what install commands
    // hand a real agent.
    const trustResp = await fetch(`${backendURL}/api/v1/install/trust`, {
        headers: { Authorization: `Bearer ${adminToken}` },
    });
    if (!trustResp.ok) {
        throw new Error(`install trust → ${trustResp.status}: ${await trustResp.text()}`);
    }
    const trust = (await trustResp.json()) as { server_key: string; tls_ca_pem?: string };
    const trustEnv: Record<string, string> = { PLATYPUS_SERVER_KEY: trust.server_key };
    if (trust.tls_ca_pem) {
        trustEnv.PLATYPUS_TLS_CA = Buffer.from(trust.tls_ca_pem, "utf8").toString("base64");
    }

    const agentHome = path.join(tmpdir, "baseline-agent");
    mkdirSync(agentHome, { recursive: true });

    // Agent CLI in 93fdd65 onwards: install-token is a positional
    // argument (not --token), and the persistent-state directory
    // moved from --identity-dir to --data-dir. Server host/port can
    // still be forced with --host / --port (used here so the e2e
    // backend's loopback bind works regardless of what's embedded
    // in the freshly-minted PAT).
    const agent = spawn(
        AGENT_BINARY,
        [
            "--server",
            `${BACKEND_HOST}:${BACKEND_PORT}`,
            "--data-dir",
            agentHome,
            patResp.token,
        ],
        {
            cwd: tmpdir,
            // A pipe that is not read fills up, and then the agent
            // blocks on its next log line and answers nothing more.
            stdio: process.env.E2E_VERBOSE_AGENT ? ["ignore", "pipe", "pipe"] : "ignore",
            env: { ...process.env, ...trustEnv },
        },
    );
    process.env.PLATYPUS_E2E_AGENT_PID = String(agent.pid);

    const reaper = () => {
        try {
            if (agent.pid) process.kill(agent.pid, "SIGKILL");
        } catch {
            /* already gone */
        }
    };
    process.once("exit", reaper);
    process.once("SIGINT", reaper);
    process.once("SIGTERM", reaper);

    if (process.env.E2E_VERBOSE_AGENT) {
        agent.stdout?.on("data", (c: Buffer) => process.stdout.write(`[baseline-agent] ${c}`));
        agent.stderr?.on("data", (c: Buffer) => process.stderr.write(`[baseline-agent!] ${c}`));
    }

    // Block globalSetup until the host row shows up, so the first
    // spec already has its populated hosts view.
    let agentID = "";
    let hostID = "";
    const deadline = Date.now() + 15_000;
    while (Date.now() < deadline) {
        const r = await fetch(`${backendURL}/api/v1/projects/${projectID}/hosts`, {
            headers: { Authorization: `Bearer ${adminToken}` },
        });
        if (r.ok) {
            const { hosts } = (await r.json()) as {
                hosts?: Array<{ id?: string; agent_id?: string }>;
            };
            if (hosts && hosts.length > 0) {
                agentID = hosts[0]?.agent_id ?? "";
                hostID = hosts[0]?.id ?? "";
                break;
            }
        }
        await new Promise((res) => setTimeout(res, 250));
    }
    if (!agentID) {
        throw new Error("globalSetup: baseline agent did not register a host in 15s");
    }

    // Published so specs can open *this* host rather than whatever
    // `tbody tr` happens to sort first. Specs that spawn their own
    // agent (22-recording-playback) leave its host row behind when the
    // process dies — there is no delete-host API — and only the
    // baseline agent gets the system plugins installed below. A spec
    // that clicked the wrong row got a 502 from /fs/list and a
    // beforeEach timeout, which is what made 40-files-chrome-contract
    // fail in a full run but pass on its own.
    process.env.PLATYPUS_E2E_BASELINE_AGENT_ID = agentID;
    process.env.PLATYPUS_E2E_BASELINE_HOST_ID = hostID;

    // Install the file + process system plugins on the baseline agent
    // so specs that exercise the Files / Terminal / Recordings flow
    // (12-host-files, 11-host-terminal, 22-recording-playback,
    // 40-files-chrome-contract, _demo/04-terminal-persistence) have
    // the plugin prereqs in place. PAT enrollment by itself only
    // installs `mandatorySystemPlugins` (including sys-info), so without this
    // step every Files / Terminal request 502s with
    // plugin_not_installed.
    await installSystemPlugin(projectID, agentID, adminToken, {
        pluginID: "com.platypus.sys-files-read",
        grantedCapabilities: ["fs.read"],
    });
    await installSystemPlugin(projectID, agentID, adminToken, {
        pluginID: "com.platypus.sys-files-write",
        grantedCapabilities: ["fs.write"],
    });
    await installSystemPlugin(projectID, agentID, adminToken, {
        pluginID: "com.platypus.sys-process",
        grantedCapabilities: ["process", "exec"],
    });
}

async function installSystemPlugin(
    projectID: string,
    agentID: string,
    adminToken: string,
    spec: {
        pluginID: string;
        grantedCapabilities: string[];
    },
): Promise<void> {
    const version = stagedSystemPluginVersion(spec.pluginID);
    const send = () => fetch(
        `${backendURL}/api/v1/projects/${projectID}/agents/${agentID}/plugins/install_system`,
        {
            method: "POST",
            headers: {
                "Content-Type": "application/json",
                Authorization: `Bearer ${adminToken}`,
            },
            body: JSON.stringify({
                plugin_id: spec.pluginID,
                version,
                granted_capabilities: spec.grantedCapabilities,
            }),
        },
    );
    // The host is listed a moment before its agent's link is up; until
    // then the answer is 404 (offline).
    let r = await send();
    for (let i = 0; r.status === 404 && i < 40; i++) {
        await new Promise((res) => setTimeout(res, 250));
        r = await send();
    }
    if (!r.ok) {
        // Already-installed (409) is fine — globalSetup is idempotent
        // across runs that reuse the same temp data dir.
        if (r.status === 409) return;
        throw new Error(
            `globalSetup: install_system ${spec.pluginID}@${version}: ${r.status} ${r.statusText}`,
        );
    }
}

// stagedSystemPluginVersion reads the version of a system plugin from
// the tree the server binary embeds, so a plugin version bump cannot
// leave globalSetup asking for a build the server no longer ships.
function stagedSystemPluginVersion(pluginID: string): string {
    const dir = path.join(REPO_ROOT, "internal/server/sysplugins/embedded/system-plugins", pluginID);
    const versions = readdirSync(dir).sort((a, b) =>
        a.localeCompare(b, undefined, { numeric: true }),
    );
    const latest = versions.at(-1);
    if (!latest) throw new Error(`globalSetup: no staged build of ${pluginID} under ${dir}`);
    return latest;
}

// Re-export the backend handle for teardown via the env-passed PID.
export type _BackendHandle = ChildProcess;
