// Runs a test that is laid over a package of the server, as code there can use what is not exported.

import { execFileSync } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

export const ROOT = path.resolve(import.meta.dirname, "../../../..");
export const temporary = () => mkdtempSync(path.join(tmpdir(), "demo-"));

export function runInServer(folder, file, env) {
    const overlay = path.join(temporary(), "overlay.json");
    writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(ROOT, folder, "demo_test.go")]: path.join(import.meta.dirname, file) } }));
    execFileSync("go", ["test", "-count=1", "-overlay", overlay, "-run", "ForDemo$", `./${folder}`], { cwd: ROOT, env: { ...process.env, ...env }, stdio: "inherit" });
}
