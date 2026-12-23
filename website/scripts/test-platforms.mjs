#!/usr/bin/env node
// Runs the system plugins and the core features on real Linux userlands and
// writes website/data/results.json, the only place a "tested" comes from.
//
//   node scripts/test-platforms.mjs [name ...]     default: every target
//   node scripts/test-platforms.mjs --arch [name ...]     the processors
//
// Build first: scripts/task build -- go
//
// --arch runs Linux agents built for other processors, under
// `architectures:` in platforms.yaml. What this machine cannot run itself goes
// through QEMU user emulation and is recorded as emulated. That needs
//   docker run --privileged --rm tonistiigi/binfmt --install all
// or the packages qemu-user-static and binfmt-support. These runs also move a
// larger file, upgrade the agent and stop it.
//
// Nothing is simulated: a real server (build/platypus-server) installs the
// signed plugins it embeds on a real agent in a container, and every check is
// a REST or WebSocket call an operator's browser makes too. A check is
// `probe:` in examples/plugins/system/<plugin>/platforms.yaml.
//
// A probe puts something known on the host (`seed`), calls the plugin and looks
// for it in the answer (`contains`), so that an empty list does not pass. What
// the server keeps itself is collected with `refresh` and read with `read`. A
// seed that prints "skip: <reason>" says that this machine cannot run the test.
//
// The host may use NET_ADMIN for nftables and SYS_ADMIN for Podman.
//
// A container shares the kernel of this machine and runs no init system, so a
// plugin with `needs: systemd` is recorded as "skip", never as tested.
//
// Behind a proxy, MATRIX_DOCKER_ARGS (JSON array) is added to the `docker run`
// that installs a target's packages, and MATRIX_PRE is run in it first.
import { execFile, execFileSync, spawn } from "node:child_process";
import { createHash, generateKeyPairSync, randomBytes } from "node:crypto";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { load } from "js-yaml";
import { REPO, systemPlugins } from "./plugins.mjs";

process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0"; // the server's own certificate, on this machine

const OUT = path.join(REPO, "website/data/results.json");
const PORT = 17443;
const run = promisify(execFile);
const docker = async (...args) => (await run("docker", args, { maxBuffer: 1 << 26 })).stdout.trim();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function until(what, seconds, fn) {
    for (const end = Date.now() + seconds * 1000; ; ) {
        const got = await fn().catch(() => null);
        if (got) return got;
        if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
        await sleep(500);
    }
}

// at reads "a.b" from an object.
const at = (o, dotted) => dotted.split(".").reduce((v, k) => v?.[k], o);
const filled = (v) => (Array.isArray(v) ? v.length > 0 : v !== undefined && v !== null && v !== "" && v !== 0);

// Podman's usual storage does not work in a container. The server asks for the
// containers as soon as a host connects, so this is there before the agent.
const STORAGE = `mkdir -p /etc/containers && cat > /etc/containers/storage.conf <<'END'
[storage]
driver = "vfs"
runroot = "/run/containers/storage"
graphroot = "/var/lib/containers/storage"
END`;

class Server {
    async start() {
        this.dir = mkdtempSync(path.join(tmpdir(), "platypus-matrix-"));
        this.host = await docker("network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}");
        this.url = `https://${this.host}:${PORT}`;
        await this.publish(); // the server looks for releases when it starts
        this.proc = spawn(path.join(REPO, "build/platypus-server"), [], {
            cwd: this.dir,
            stdio: "ignore",
            env: {
                PATH: process.env.PATH, HOME: this.dir, PLATYPUS_DEV: "1", PLATYPUS_DATA_DIR: this.dir,
                PLATYPUS_EXTERNAL_ADDR: `${this.host}:${PORT}`, PLATYPUS_LISTEN: `${this.host}:${PORT}`,
            },
        });
        const secretFile = path.join(this.dir, "bootstrap.secret");
        await until("the server", 60, async () => existsSync(secretFile) && (await fetch(`${this.url}/readyz`)).ok);
        const auth = await this.call("POST", "/auth/bootstrap", {
            secret: readFileSync(secretFile, "utf8").trim(), username: "matrix", password: crypto.randomUUID(),
        });
        this.token = auth.session_token;
        await this.call("PUT", "/admin/settings/enrollment.require_approval", { value: false });
        const { projects } = await this.call("GET", "/projects");
        this.project = `/projects/${projects[0].id}`;
    }

    // publish makes two versions of the agents under test, signed with a key of
    // this run: the first is installed, the server offers the second.
    async publish() {
        if (!archs) return;
        const key = path.join(this.dir, "release.pem"), { publicKey, privateKey } = generateKeyPairSync("ed25519");
        writeFileSync(key, privateKey.export({ type: "pkcs8", format: "pem" }), { mode: 0o600 });
        for (const [VERSION, dir] of [[INSTALLED, "installed"], [OFFERED, "releases"]]) await run(path.join(REPO, "scripts/release-publish.sh"), [], {
            cwd: REPO, maxBuffer: 1 << 26,
            env: {
                ...process.env, VERSION, CHANNEL: "stable", RELEASES_DIR: path.join(this.dir, dir), AGENT_SIGNING_PRIVKEY_PEM: key,
                AGENT_SIGNING_PUBKEY_B64: Buffer.from(publicKey.export({ format: "jwk" }).x, "base64url").toString("base64"),
                PLATFORMS: chosen.map((t) => `linux/${t.id}`).join(" "),
            },
        });
    }

    agentFor(target) {
        return archs ? path.join(this.dir, `installed/artifacts/${INSTALLED}/linux/${target.id}/platypus-agent`) : path.join(REPO, "build/platypus-agent");
    }

    async raw(method, route, body) {
        const json = typeof body === "object" && !Buffer.isBuffer(body);
        return fetch(`${this.url}/api/v1${route}`, {
            method,
            headers: { ...(this.token && { Authorization: `Bearer ${this.token}` }), ...(json && { "Content-Type": "application/json" }) },
            body: json ? JSON.stringify(body) : body,
        });
    }

    async call(method, route, body) {
        let r;
        // Several hosts at once are more calls than the server lets one user make.
        while ((r = await this.raw(method, route, body)).status === 429) await sleep(1000 * (Number(r.headers.get("Retry-After")) || 1));
        const text = await r.text();
        if (!r.ok) throw new Error(`${method} ${route.split("?")[0]}: ${r.status} ${text.slice(0, 200)}`);
        try { return JSON.parse(text); } catch { return text; }
    }

    stop() {
        this.proc?.kill();
        if (this.dir) rmSync(this.dir, { recursive: true, force: true });
    }
}

// The features no plugin stands for: each returns a detail or throws.
const core = {
    async exec(s, agent) {
        const r = await s.call("POST", `${agent}/exec`, { command: "/bin/sh", args: ["-c", "echo platypus-$((40+2))"] });
        const out = JSON.stringify(r);
        if (!out.includes("platypus-42") && !out.includes(btoa("platypus-42\n"))) throw new Error(`unexpected answer ${out.slice(0, 200)}`);
    },
    async files(s, agent) {
        const text = "written by the platform test\n";
        const q = "path=/tmp/platypus/check.txt";
        await s.call("PUT", `${agent}/fs/write?${q}&mkdirs=true`, text);
        const back = await (await s.raw("GET", `${agent}/fs/read?${q}`)).text();
        if (back !== text) throw new Error(`read back ${back.slice(0, 100)}`);
        const { entries } = await s.call("GET", `${agent}/fs/list?path=/tmp/platypus`);
        if (!entries.some((e) => e.name === "check.txt")) throw new Error("the new file is not listed");
        await s.call("DELETE", `${agent}/fs/remove?${q}`);
    },
    async terminal(s, agent) {
        const ws = new WebSocket(`${s.url.replace("https", "wss")}/api/v1${agent}/terminal/ws`, ["tty", `Bearer.${s.token}`]);
        ws.binaryType = "arraybuffer";
        let shell = "", out = "";
        try {
            await new Promise((resolve, reject) => {
                setTimeout(() => reject(new Error(`no answer from the shell: ${out.slice(0, 200)}`)), 15000).unref();
                ws.onopen = () => ws.send(new TextEncoder().encode(`1${JSON.stringify({ columns: 100, rows: 30 })}`));
                ws.onclose = (e) => reject(new Error(`closed: ${e.code} ${e.reason}`));
                ws.onmessage = ({ data }) => {
                    const text = new TextDecoder().decode(data);
                    if (text[0] === "4") {
                        shell = text.slice(1);
                        // The echo of the input holds the sum, the answer its result.
                        ws.send(new TextEncoder().encode("0echo tty-$((40+2)); test -t 0 && echo is-a-$((1))-tty\n"));
                    } else out += text.slice(1);
                    if (out.includes("tty-42") && out.includes("is-a-1-tty")) resolve();
                };
            });
        } finally {
            ws.close();
        }
        return `started ${shell}`;
    },
};

// Only for a processor: they take long, or end the agent.
const last = {
    async transfer(s, agent, { sh }) {
        const sum = (b) => createHash("sha256").update(b).digest("hex");
        const file = randomBytes(20 << 20), q = "path=/tmp/platypus-transfer";
        const up = await s.raw("PUT", `${agent}/fs/upload?${q}&total_bytes=${file.length}`, file);
        if (!up.ok) throw new Error(`upload: ${up.status} ${(await up.text()).slice(0, 200)}`);
        if (!(await sh("sha256sum /tmp/platypus-transfer")).startsWith(sum(file))) throw new Error("the host has another checksum after the upload");
        const back = Buffer.from(await (await s.raw("GET", `${agent}/fs/read?${q}`)).arrayBuffer());
        if (sum(back) !== sum(file)) throw new Error(`another checksum after the download of ${back.length} bytes`);
        return "20 MiB up and down, same checksum";
    },
    async upgrade(s, agent, { sh }) {
        const r = await s.call("POST", `${agent}/upgrade`, {});
        if (r.status === "failed") throw new Error(`${r.error_code}: ${r.error_message}`);
        await until("the new agent", 120, async () => (await sh("/usr/local/bin/platypus-agent --version")).includes(OFFERED) && core.exec(s, agent).then(() => true));
        return `from ${INSTALLED} to ${OFFERED}`;
    },
    async stop(s, agent, { name }) {
        await docker("stop", "-t", "30", name);
        const code = await docker("inspect", name, "-f", "{{.State.ExitCode}}");
        if (code !== "0") throw new Error(`exit code ${code}`);
    },
};

class Skip extends Error {}

async function callPlugin(s, host, id, probe, cursor) {
    const { results: [r] } = await s.call("POST", `${s.project}/agents/bulk/plugin_call`, {
        agent_ids: [host.agent_id], plugin_id: id, method: probe.method, payload: btoa(JSON.stringify({ ...probe.request, ...(cursor && { cursor }) })), timeout_ms: 60000,
    });
    if (!r.ok) throw new Error(r.error);
    const reply = JSON.parse(Buffer.from(r.payload ?? "", "base64").toString() || "{}");
    if (reply.error) throw new Error(String(reply.error));
    return reply;
}

async function plugin(s, host, id, probe, sh) {
    const skip = sh && probe.seed && (await sh(probe.seed)).match(/^skip: (.*)$/m);
    if (skip) throw new Skip(skip[1]);
    if (probe.refresh) await s.call("POST", `${s.project}/hosts/${host.id}/${probe.refresh}`, {});
    let got, text = "", cursor;
    // A paged answer is read to its end: a first page may well be empty.
    for (let page = 0; page < 50; page++) {
        const reply = probe.read
            ? await s.call("GET", `${s.project}/hosts/${host.id}/${probe.read}${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ""}`)
            : await callPlugin(s, host, id, probe, cursor);
        text += JSON.stringify(reply);
        const part = at(reply, probe.expect);
        got = Array.isArray(got) ? got.concat(part ?? []) : part;
        cursor = reply.next_cursor;
        if ((!probe.read && reply.done !== false) || !cursor) break;
    }
    if (!filled(got)) throw new Error(`"${probe.expect}" is empty`);
    if (probe.contains && !text.includes(probe.contains)) throw new Error(`${probe.contains} is not in the answer`);
    return Array.isArray(got) ? `${got.length} ${probe.expect.split(".").at(-1).replaceAll("_", " ")}` : undefined;
}

// collect calls every plugin that passed once more, one after another: what a
// host costs whose data the server reads in full.
async function collect(s, host, plugins, results, sh) {
    const start = Date.now();
    for (const p of plugins) if (results[p.id].result === "pass") for (const probe of [p.platforms.probe].flat()) await plugin(s, host, p.id, probe);
    const seconds = Math.round((Date.now() - start) / 100) / 10;
    return { seconds, peak_mb: Math.round(Number((await sh("cat /proc/1/status")).match(/VmHWM:\s+(\d+)/)[1]) / 1024) };
}

const nameOf = (target) => `platypus-matrix-${target.id}`;
const platformOf = (target) => (archs ? ["--platform", target.platform ?? `linux/${target.id}`] : []);

// prepare makes the image of a target, with its packages.
async function prepare(target) {
    const name = nameOf(target);
    try {
        await docker("run", "--name", name, ...platformOf(target), ...JSON.parse(process.env.MATRIX_DOCKER_ARGS ?? "[]"), target.image,
            "sh", "-c", `set -e\n${process.env.MATRIX_PRE ?? ""}\n${target.setup}\n${STORAGE}`);
        await docker("commit", name, `${name}:prepared`);
    } finally {
        await docker("rm", "-f", name);
    }
}

async function testTarget(s, target) {
    const name = nameOf(target);
    const sh = (script) => docker("exec", name, "sh", "-ec", script);
    const { token } = await s.call("POST", `${s.project}/pat-tokens`, { description: name, ttl_seconds: 3600, max_uses: 1 });
    const trust = await s.call("GET", "/install/trust");
    const results = {}, patience = target.emulated ? 4 : 1;
    const check = async (key, fn) => {
        try {
            const detail = await fn();
            results[key] = { result: "pass", ...(detail && { detail }) };
        } catch (e) {
            results[key] = { result: e instanceof Skip ? "skip" : "fail", detail: (e.stderr?.trim().split("\n").at(-1) || e.message.split("\n")[0]).slice(0, 240) };
        }
        console.log(`${target.id.padEnd(7)} ${results[key].result}  ${key}  ${results[key].detail ?? ""}`);
    };
    const env = { PLATYPUS_INSTALL_TOKEN: token, PLATYPUS_SERVER_KEY: trust.server_key, PLATYPUS_TLS_CA: btoa(trust.tls_ca_pem ?? "") };
    try {
        await docker("create", "--name", name, ...platformOf(target), "--hostname", name, "--cap-add", "NET_ADMIN", "--cap-add", "SYS_ADMIN", ...Object.entries(env).flatMap(([k, v]) => ["-e", `${k}=${v}`]),
            `${name}:prepared`, "/usr/local/bin/platypus-agent", "--server", `${s.host}:${PORT}`, "--data-dir", "/var/lib/platypus");
        await docker("cp", s.agentFor(target), `${name}:/usr/local/bin/platypus-agent`);
        await docker("start", name);
        const release = await sh('. /etc/os-release; echo "$PRETTY_NAME"');
        const digest = await docker("image", "inspect", target.image, "-f", "{{index .RepoDigests 0}}");

        const plugins = systemPlugins().filter((p) => p.platforms.probe && (!p.os.length || p.os.includes("linux")));
        const host = await until("the host", 60 * patience, async () =>
            (await s.call("GET", `${s.project}/hosts?q=${name}`)).hosts?.find((h) => h.hostname === name && h.agent_id));
        const agent = `${s.project}/agents/${host.agent_id}`;
        const all = systemPlugins().filter((p) => !p.os.length || p.os.includes("linux"));
        const want = all.filter((p) => !p.platforms.optional).map((p) => p.id);
        await check("core.link", () => until("the plugins to be installed", 180 * patience, async () => {
            const list = await s.call("GET", `${agent}/plugins`);
            const have = JSON.stringify(list);
            return want.every((id) => have.includes(`"${id}"`)) && `linked, ${want.length} plugins installed`;
        }));
        for (const [key, fn] of Object.entries(core)) await check(`core.${key}`, () => fn(s, agent));
        for (const p of plugins) {
            if (p.platforms.needs?.includes("systemd")) results[p.id] = { result: "skip", detail: "a container runs no systemd", version: p.version };
            else {
                await check(p.id, async () => {
                    if (p.platforms.optional) await s.call("POST", `${agent}/plugins/install_system`, {
                        plugin_id: p.id, version: p.version, granted_capabilities: Object.keys(p.manifest.capabilities ?? {}),
                    });
                    const details = [];
                    for (const probe of [p.platforms.probe].flat()) details.push(await plugin(s, host, p.id, probe, sh));
                    return details.filter(Boolean).join(", ");
                });
                results[p.id].version = p.version;
            }
        }
        // Last, since the first record takes up to two minutes.
        await check("core.usage", () => until("a record of the usage", 180, async () => {
            const { points } = await s.call("GET", `${s.project}/hosts/${host.id}/metrics`);
            const last = points.at(-1);
            return last?.cpu && last.memory && `${last.memory.avg.toFixed(0)} % memory`;
        }));
        if (!archs) return { release, image: digest, results };
        const collection = await collect(s, host, plugins, results, sh);
        for (const [key, fn] of Object.entries(last)) await check(`core.${key}`, () => fn(s, agent, { sh, name }));
        return { release, image: digest, emulated: target.emulated, collection, results };
    } finally {
        if (process.env.KEEP) console.log(`  kept container ${name}`);
        else try { await docker("rm", "-f", name); await docker("rmi", `${name}:prepared`); } catch { /* never started */ }
    }
}

const { targets, architectures } = load(readFileSync(path.join(REPO, "website/data/platforms.yaml"), "utf8"));
const archs = process.argv[2] === "--arch";
const only = process.argv.slice(archs ? 3 : 2);
const [INSTALLED, OFFERED] = ["0.0.1", "0.0.2"];
const host = await docker("version", "-f", "{{.Server.Arch}}");
const emulated = (arch) => arch !== host && !(arch === "386" && host === "amd64");
const chosen = (archs ? architectures.map((a) => ({ ...a, emulated: emulated(a.id) })) : targets).filter((t) => t.image && (!only.length || only.includes(t.id)));
const all = { runs: {}, architectures: {}, ...(existsSync(OUT) && JSON.parse(readFileSync(OUT, "utf8"))) };
const server = new Server();
process.on("exit", () => server.stop());
await server.start();
const about = {
    environment: "container",
    arch: host,
    date: new Date().toISOString().slice(0, 10),
    commit: execFileSync("git", ["-C", REPO, "rev-parse", "--short=12", "HEAD"], { encoding: "utf8" }).trim(),
    by: "website/scripts/test-platforms.mjs",
};
let broken = 0;
const prepared = chosen.map((t) => prepare(t).then(() => null, (e) => e));
const test = async (t) => {
    try {
        const failed = await prepared[chosen.indexOf(t)];
        if (failed) throw failed;
        all[archs ? "architectures" : "runs"][t.id] = { ...(await testTarget(server, t)), ...about, ...(archs && { arch: t.id }) };
        writeFileSync(OUT, JSON.stringify(all, null, 2) + "\n");
    } catch (e) {
        broken++;
        console.error(`${t.id}: not tested, the earlier result stays: ${e.message}`);
    }
};
// One processor after another and alone, since their time is measured.
if (archs) await Promise.all(prepared);
if (archs) for (const t of chosen) await test(t);
else await Promise.all(chosen.map(test));
process.exit(broken ? 1 : 0);
