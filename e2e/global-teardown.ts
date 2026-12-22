import { rmSync } from "node:fs";

import { killBackend } from "./fixtures/backend";

// globalTeardown runs once after all specs. Kills the backend, then
// removes the temp dir. Per-spec agents clean themselves up via their
// own afterEach / fixture scopes. Frontend is managed by Playwright's
// webServer.
export default async function globalTeardown() {
    const tmpdir = process.env.PLATYPUS_E2E_TMPDIR;
    if (tmpdir) {
        try {
            // platypus-server prompts "Exit? [Y/N]" on SIGTERM/SIGINT
            // (interactive shell ergonomics). Stdin is closed in tests
            // so the prompt loops forever; skip the polite signal and
            // SIGKILL directly. The temp DB gets removed below anyway.
            killBackend(tmpdir);
        } catch (e) {
            // PID gone is fine — most likely it crashed and we missed it.
            if (process.env.E2E_VERBOSE_BACKEND) {
                console.warn(`[e2e] could not signal the backend: ${String(e)}`);
            }
        }
        try {
            rmSync(tmpdir, { recursive: true, force: true });
        } catch {
            // best-effort cleanup; don't fail the run on a stuck file.
        }
    }
}
