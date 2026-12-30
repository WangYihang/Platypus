import { ChildProcess, spawn, spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { test as base } from "@playwright/test";

import { AGENT_BINARY, BACKEND_HOST, BACKEND_PORT, backendURL } from "./env";
import { agentTrustEnv, getInstallTrust, issuePAT, listProjectHosts, waitForHosts } from "./api";

// Per-project enrollment credentials minted lazily on first use and
// shared across every spec in the run. max_uses is bumped high enough
// that dozens of agents can redeem the single PAT. The trust material
// (server link key + extra TLS CA) comes from /api/v1/install/trust,
// the same values install commands carry.
interface EnrollCreds {
    pat: string;
    trustEnv: Record<string, string>;
}
const enrollCache = new Map<string, Promise<EnrollCreds>>();

function getAdminToken(): string {
    const tok = process.env.PLATYPUS_E2E_ADMIN_TOKEN;
    if (!tok) throw new Error("PLATYPUS_E2E_ADMIN_TOKEN not set (globalSetup failed?)");
    return tok;
}

async function ensureEnrollCreds(projectID: string): Promise<EnrollCreds> {
    const cached = enrollCache.get(projectID);
    if (cached) return cached;
    const p = (async () => {
        const adminToken = getAdminToken();
        // max_uses = 100 covers every agent the test suite spawns —
        // MintPAT coerces 0 to 1 (single-use) which would starve the
        // second spec that asks for an agent.
        const pat = await issuePAT(backendURL, adminToken, projectID, {
            description: "e2e-agent-enrollment",
            ttl_seconds: 3600,
            max_uses: 100,
        });
        const trust = await getInstallTrust(backendURL, adminToken);
        return {
            pat: pat.token,
            trustEnv: agentTrustEnv(trust),
        };
    })();
    enrollCache.set(projectID, p);
    return p;
}

export interface AgentHandle {
    pid: number;
    proc: ChildProcess;
    dataDir: string;
    // Starts it again with the identity it has, once it has ended.
    restart: () => Promise<AgentHandle>;
    kill: () => Promise<void>;
}

// spawnAgent is the canonical way to start a platypus-agent against
// the e2e backend. Handles PAT minting, server trust injection, identity
// dir isolation, and the host-appears wait.
interface SpawnAgentOpts {
    projectID: string;
    labelForLogs?: string;
    waitForHost?: boolean; // default true; waits until a new host row appears
    waitTimeoutMs?: number; // default 15_000
    // Of a line to the server; see fixtures/line.
    port?: number;
    // A home directory of its own; the others share ~/.platypus/proof.json.
    ownHome?: boolean;
    // Run it as on a host, also where the tests run in a cloud sandbox.
    asOnHost?: boolean;
    // What the agent finds instead of this machine's; see canPretend.
    machine?: Machine;
    // Install it so that the host only lets itself be looked at.
    lookOnly?: boolean;
}

interface Machine {
    machineID: string;
    uuid: string;
    serial: string;
}

/** Whether an agent can be shown another machine: it takes a mount namespace,
 *  and an agent in a container does not look at the machine. */
export const canPretend = () => !fs.existsSync("/.dockerenv") && spawnSync("unshare", ["-rm", "mount", "-t", "tmpfs", "none", "/sys/class"]).status === 0;

// Cloud sandboxes say in this file that they are a container.
const NO_CONTAINER = "{ [ ! -e /run/systemd/container ] || mount --bind /dev/null /run/systemd/container; }";

// pretend is the command before the agent's that puts files of its own over the
// machine's.
function pretend({ machineID, uuid, serial }: Machine): string[] {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-machine-"));
    const dmi = path.join(dir, "class/dmi/id");
    fs.mkdirSync(dmi, { recursive: true });
    fs.writeFileSync(path.join(dir, "machine-id"), `${machineID}\n`);
    for (const [name, value] of Object.entries({ product_uuid: uuid, product_serial: serial, sys_vendor: "Dell Inc.", product_name: "PowerEdge R650" })) {
        fs.writeFileSync(path.join(dmi, name), `${value}\n`);
    }
    const mounts = [
        'mount --bind "$0/class" /sys/class',
        'mount --bind "$0/machine-id" /etc/machine-id',
        NO_CONTAINER,
        'exec "$@"',
    ].join(" && ");
    return ["unshare", "-rm", "sh", "-c", mounts, dir];
}

export async function spawnAgent(opts: SpawnAgentOpts): Promise<AgentHandle> {
    const creds = await ensureEnrollCreds(opts.projectID);
    const adminToken = getAdminToken();
    const beforeCount = (
        await listProjectHosts(backendURL, adminToken, opts.projectID)
    ).length;

    const agentHome = fs.mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-agent-"));

    // CLI shape: install token is positional, --server carries
    // host:port in one flag, --data-dir overrides persistent state
    // location.
    const args = [
        "--server",
        `${BACKEND_HOST}:${opts.port ?? BACKEND_PORT}`,
        "--data-dir",
        agentHome,
    ];
    args.push(creds.pat);

    const env = {
        ...creds.trustEnv,
        ...(opts.ownHome && { HOME: fs.mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-home-")) }),
        ...(opts.lookOnly && { PLATYPUS_LOOK_ONLY: "1" }),
    };
    const before = opts.machine
        ? pretend(opts.machine)
        : opts.asOnHost && fs.existsSync("/run/systemd/container") && canPretend()
          ? ["unshare", "-rm", "sh", "-c", `${NO_CONTAINER} && exec "$@"`, "sh"]
          : undefined;
    const handle = launch(args, agentHome, env, opts.labelForLogs || "agent", before);
    if (opts.waitForHost !== false) {
        await waitForHosts(
            backendURL,
            adminToken,
            opts.projectID,
            beforeCount + 1,
            opts.waitTimeoutMs ?? 15_000,
        );
    }
    return handle;
}

/** Starts an agent; the caller has its credentials. */
export function launch(args: string[], agentHome: string, env: Record<string, string>, label: string, before: string[] = []): AgentHandle {
    const [command, ...rest] = [...before, AGENT_BINARY, ...args];
    const proc = spawn(command, rest, {
        // Not a pipe unless it is read: see the baseline agent in
        // global-setup.
        stdio: process.env.E2E_VERBOSE_AGENT ? ["ignore", "pipe", "pipe"] : "ignore",
        env: {
            ...process.env,
            ...env,
        },
    });
    if (!proc.pid) throw new Error(`failed to spawn agent: ${label}`);

    if (process.env.E2E_VERBOSE_AGENT) {
        proc.stdout?.on("data", (c: Buffer) => process.stdout.write(`[${label}] ${c}`));
        proc.stderr?.on("data", (c: Buffer) => process.stderr.write(`[${label}!] ${c}`));
    }

    return {
        pid: proc.pid,
        proc,
        dataDir: agentHome,
        restart: async () => launch(["--data-dir", agentHome], agentHome, env, label, before),
        async kill() {
            try {
                process.kill(proc.pid!, "SIGTERM");
            } catch {
                /* already gone */
            }
            await new Promise<void>((resolve) => {
                if (proc.exitCode !== null || proc.signalCode) return resolve();
                const t = setTimeout(() => {
                    try {
                        process.kill(proc.pid!, "SIGKILL");
                    } catch {
                        /* already gone */
                    }
                    resolve();
                }, 2_000);
                proc.once("exit", () => {
                    clearTimeout(t);
                    resolve();
                });
            });
            try {
                fs.rmSync(agentHome, { recursive: true, force: true });
            } catch {
                /* best-effort */
            }
        },
    };
}

// startExtraAgent is the signature multi-agent specs call: spawn one
// extra agent against the project, wait until a new session appears.
export function startExtraAgent(projectID: string, _adminToken?: string): Promise<AgentHandle> {
    return spawnAgent({ projectID, labelForLogs: "agent+" });
}

// liveAgent fixture: spawns one agent for the "default" project and
// tears it down at the end of the spec. Specs that only need "any
// agent is online" import { expect, test } from "../fixtures/agent"
// and declare liveAgent as a fixture arg.
export const test = base.extend<{ liveAgent: AgentHandle }>({
    liveAgent: async ({}, use) => {
        const projects = JSON.parse(
            process.env.PLATYPUS_E2E_PROJECTS || "[]",
        ) as Array<{ slug: string; id: string }>;
        const def = projects.find((p) => p.slug === "default");
        if (!def) throw new Error("default project missing from PLATYPUS_E2E_PROJECTS");
        const handle = await spawnAgent({ projectID: def.id, labelForLogs: "live-agent" });
        await use(handle);
        await handle.kill();
    },
});

export { expect } from "@playwright/test";
