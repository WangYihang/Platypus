import { type ChildProcess, spawn } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import * as path from "node:path";

import { waitForBackend } from "./api";
import { BACKEND_HOST, SERVER_BINARY, STACK, backendPort, backendURL } from "./env";

// The server of a stack. global-setup starts it; a spec may kill it and
// start it again on the same data. Its pid is in a file, so that whoever
// comes next, the teardown too, finds the one that runs now.
const pidFile = (tmpdir: string) => path.join(tmpdir, "e2e-server.pid");

// Server config switched to env / flag inputs in ec0af4d (kong;
// YAML and viper retired). The full surface lives in
// internal/utils/config/config.go; we set the three required
// bootstrap inputs and leave the rest at defaults:
//
//   PLATYPUS_EXTERNAL_ADDR — agent-facing; drives TLS cert SAN
//   PLATYPUS_LISTEN        — bind address (defaults to 0.0.0.0:port,
//                             but we pin it to 127.0.0.1 so the e2e
//                             box doesn't expose the port to the LAN)
//   PLATYPUS_METRICS_LISTEN — its default is one port, and every stack
//                             needs its own
//   PLATYPUS_DATA_DIR      — persistent state root (db, recordings,
//                             ca.kek, bootstrap.secret …)
//   PLATYPUS_DEV           — opts into the on-disk KEK fallback so
//                             we don't have to mint and feed a real
//                             one into PLATYPUS_CA_KEK
export function spawnBackend(tmpdir: string, output: "pipe" | "ignore", stack = STACK, env: Record<string, string> = {}): ChildProcess {
    const addr = `${BACKEND_HOST}:${backendPort(stack)}`;
    const backend = spawn(SERVER_BINARY, [], {
        cwd: tmpdir,
        stdio: ["ignore", output, output],
        // One that a spec starts outlives the spec's worker.
        detached: output === "ignore",
        env: {
            ...process.env,
            PLATYPUS_EXTERNAL_ADDR: addr,
            PLATYPUS_LISTEN: addr,
            PLATYPUS_METRICS_LISTEN: `${BACKEND_HOST}:${9464 + stack}`,
            PLATYPUS_DATA_DIR: tmpdir,
            PLATYPUS_DEV: "1",
            ...env,
        },
    });
    if (backend.pid) writeFileSync(pidFile(tmpdir), String(backend.pid));
    return backend;
}

/** Kills the server at once, as a crash would. */
export function killBackend(tmpdir = process.env.PLATYPUS_E2E_TMPDIR!): void {
    process.kill(Number(readFileSync(pidFile(tmpdir), "utf8")), "SIGKILL");
}

/** Stops the server as an update does, and says how many milliseconds that took. */
export async function stopBackend(): Promise<number> {
    const pid = Number(readFileSync(pidFile(process.env.PLATYPUS_E2E_TMPDIR!), "utf8"));
    const began = Date.now();
    process.kill(pid, "SIGTERM");
    for (;;) {
        try {
            process.kill(pid, 0);
        } catch {
            return Date.now() - began;
        }
        await new Promise((r) => setTimeout(r, 20));
    }
}

/** Starts it again on the data it had. */
export async function restartBackend(env: Record<string, string> = {}): Promise<void> {
    spawnBackend(process.env.PLATYPUS_E2E_TMPDIR!, "ignore", STACK, env).unref();
    await waitForBackend(backendURL);
}
