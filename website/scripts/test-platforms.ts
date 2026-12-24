#!/usr/bin/env node
// Runs the system plugins and the core features on real Linux userlands and
// writes website/data/results.json, the only place a "tested" comes from.
//
//   node scripts/test-platforms.ts [name ...]     default: every target
//   node scripts/test-platforms.ts --arch [name ...]     the processors
//   node scripts/test-platforms.ts --versions <tag> <folder>
//   node scripts/test-platforms.ts --programs     the Linux server and platypus-cli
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
// --versions runs each of two agents, that of a release and the one just built,
// against each of the two servers. The folder has platypus-server and
// platypus-agent of the release. An administrator approves the host; nothing is
// upgraded.
//
// --programs builds the server and platypus-cli for each processor that has a
// Linux release of them, connects an agent on this machine to each server, and
// lets each platypus-cli verify a signed plugin.
//
// Nothing is simulated: a real server (build/platypus-server) installs the
// signed plugins it embeds on a real agent in a container, and every check is
// a REST or WebSocket call an operator's browser makes too. A check is
// `probe:` in plugins/system/<plugin>/platforms.yaml.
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
// MATRIX_PORT and MATRIX_OUT are for a second run beside the first.
import { type ChildProcess, execFile, execFileSync, spawn } from "node:child_process";
import { createHash, generateKeyPairSync, randomBytes } from "node:crypto";
import { once } from "node:events";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { z } from "astro/zod";
import { type Probe, REPO, type Result, checked, parseJson, readPlatforms, readResults, targetsOf } from "../src/lib/data.ts";
import { inside, listOf, must, reason } from "../src/lib/util.ts";
import { EMBEDDED, type SystemPlugin, short, systemPlugins } from "./plugins.ts";

process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0"; // the server's own certificate, on this machine

const OUT = path.resolve(process.env.MATRIX_OUT ?? path.join(REPO, "website/data/results.json"));
const BUILD = path.join(REPO, "build");
const PORT = process.env.MATRIX_PORT ?? 17443;
const run = promisify(execFile);
const docker = async (...args: string[]) => (await run("docker", args, { maxBuffer: 1 << 26 })).stdout.trim();
const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** What a container is made from: a system, or Debian for a processor. */
interface Machine { id: string; image: string; setup: string; platform?: string | undefined; emulated?: boolean }
/** Runs a script in the container of a host. */
type Shell = (script: string) => Promise<string>;
type Results = Record<string, Result>;
type Json = Record<string, unknown>;

async function until<T>(what: string, seconds: number, fn: () => Promise<T | false | "" | null | undefined>): Promise<T> {
    for (const end = Date.now() + seconds * 1000; ; ) {
        const got = await fn().catch(() => null);
        if (got) return got;
        if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
        await sleep(500);
    }
}

// dig reads "a.b" from an object.
const dig = (o: unknown, dotted: string) => dotted.split(".").reduce(inside, o);
const filled = (v: unknown) => (Array.isArray(v) ? v.length > 0 : v !== undefined && v !== null && v !== "" && v !== 0);

// Podman's usual storage does not work in a container. The server asks for the
// containers as soon as a host connects, so this is there before the agent.
const STORAGE = `mkdir -p /etc/containers && cat > /etc/containers/storage.conf <<'END'
[storage]
driver = "vfs"
runroot = "/run/containers/storage"
graphroot = "/var/lib/containers/storage"
END`;

// What is read of the answers of the server.
const Named = z.object({ id: z.string() });
const Host = Named.extend({ hostname: z.string().optional(), agent_id: z.string().optional(), approval_status: z.string().optional(), online: z.boolean().optional() });
type Host = z.infer<typeof Host>;
const Answers = {
    login: z.object({ session_token: z.string() }), projects: z.object({ projects: z.array(Named) }), hosts: z.object({ hosts: z.array(Host).nullish() }),
    token: z.object({ token: z.string() }), trust: z.object({ server_key: z.string(), tls_ca_pem: z.string().optional() }),
    list: z.object({ entries: z.array(z.object({ name: z.string() })) }),
    upgrade: z.object({ status: z.string().optional(), error_code: z.string().optional(), error_message: z.string().optional() }),
    watched: z.object({ files: z.array(z.object({ path: z.string(), package: z.unknown().optional() })), next_cursor: z.string().nullish() }),
    changes: z.object({ changes: z.array(z.object({ id: z.union([z.string(), z.number()]), change: z.string(), review: z.string().optional() })) }),
    diff: z.object({ lines: z.unknown().optional(), reason: z.unknown().optional() }),
    called: z.object({ results: z.tuple([z.object({ ok: z.boolean(), error: z.string().optional(), payload: z.string().nullish() })]) }),
    metrics: z.object({ points: z.array(z.object({ cpu: z.unknown().optional(), memory: z.object({ avg: z.number() }).nullish() })) }),
    plugins: z.object({ plugins: z.array(z.object({ plugin_id: z.string().optional(), id: z.string().optional() })).nullish() }),
};

class Server {
    dir = "";
    host = "";
    url = "";
    token = "";
    project = "";
    proc: ChildProcess | undefined;

    async start(folder = BUILD) {
        this.dir = mkdtempSync(path.join(tmpdir(), "platypus-matrix-"));
        this.host = await docker("network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}");
        this.url = `https://${this.host}:${PORT}`;
        await this.publish(); // the server looks for releases when it starts
        this.proc = spawn(path.join(folder, "platypus-server"), [], {
            cwd: this.dir,
            stdio: "ignore",
            env: {
                PATH: process.env.PATH, HOME: this.dir, PLATYPUS_DEV: "1", PLATYPUS_DATA_DIR: this.dir, PLATYPUS_METRICS_LISTEN: "off",
                PLATYPUS_EXTERNAL_ADDR: `${this.host}:${PORT}`, PLATYPUS_LISTEN: `${this.host}:${PORT}`,
            },
        });
        const secretFile = path.join(this.dir, "bootstrap.secret");
        await until("the server", 60, async () => existsSync(secretFile) && (await fetch(`${this.url}/readyz`)).ok);
        const auth = await this.ask(Answers.login, "POST", "/auth/bootstrap", {
            secret: readFileSync(secretFile, "utf8").trim(), username: "matrix", password: crypto.randomUUID(),
        });
        this.token = auth.session_token;
        await this.call("PUT", "/admin/settings/enrollment.require_approval", { value: pairs });
        const { projects } = await this.ask(Answers.projects, "GET", "/projects");
        this.project = `/projects/${must(projects[0], "the first project").id}`;
    }

    // publish makes two versions of the agents under test, signed with a key of
    // this run: the first is installed, the server offers the second.
    async publish() {
        if (!archs) return;
        const key = path.join(this.dir, "release.pem"), { publicKey, privateKey } = generateKeyPairSync("ed25519");
        writeFileSync(key, privateKey.export({ type: "pkcs8", format: "pem" }), { mode: 0o600 });
        for (const [VERSION, dir] of [[INSTALLED, "installed"], [OFFERED, "releases"]] as const) await run(path.join(REPO, "scripts/release-publish.sh"), [], {
            cwd: REPO, maxBuffer: 1 << 26,
            env: {
                ...process.env, VERSION, CHANNEL: "stable", RELEASES_DIR: path.join(this.dir, dir), AGENT_SIGNING_PRIVKEY_PEM: key,
                AGENT_SIGNING_PUBKEY_B64: Buffer.from(must(publicKey.export({ format: "jwk" }).x, "the public key"), "base64url").toString("base64"),
                PLATFORMS: chosen.map((t) => `linux/${t.id}`).join(" "),
            },
        });
    }

    agentFile(dir: "installed" | "releases", version: string, target: Machine) {
        return path.join(this.dir, `${dir}/artifacts/${version}/linux/${target.id}/platypus-agent`);
    }

    agentFor(target: Machine) {
        return archs ? this.agentFile("installed", INSTALLED, target) : path.join(BUILD, "platypus-agent");
    }

    async raw(method: string, route: string, body?: string | Uint8Array<ArrayBuffer> | Json) {
        const json = typeof body === "object" && !(body instanceof Uint8Array);
        return fetch(`${this.url}/api/v1${route}`, {
            method,
            headers: { ...(this.token && { Authorization: `Bearer ${this.token}` }), ...(json && { "Content-Type": "application/json" }) },
            body: json ? JSON.stringify(body) : body,
        });
    }

    /** Calls the server and gives its answer as the type that was asked for. */
    async ask<T>(schema: z.ZodType<T, T>, method: string, route: string, body?: Json): Promise<T> {
        return checked(schema, await this.call(method, route, body), `${method} ${route.split("?")[0]}`);
    }

    async call(method: string, route: string, body?: string | Json): Promise<unknown> {
        let r: Response;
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
type Check = (s: Server, agent: string) => Promise<string | void>;
const exec: Check = async (s, agent) => {
    const r = await s.call("POST", `${agent}/exec`, { command: "/bin/sh", args: ["-c", "echo platypus-$((40+2))"] });
    const out = JSON.stringify(r);
    if (!out.includes("platypus-42") && !out.includes(btoa("platypus-42\n"))) throw new Error(`unexpected answer ${out.slice(0, 200)}`);
};
const core: Record<string, Check> = {
    exec,
    async files(s, agent) {
        const text = "written by the platform test\n";
        const q = "path=/tmp/platypus/check.txt";
        await s.call("PUT", `${agent}/fs/write?${q}&mkdirs=true`, text);
        const back = await (await s.raw("GET", `${agent}/fs/read?${q}`)).text();
        if (back !== text) throw new Error(`read back ${back.slice(0, 100)}`);
        const { entries } = await s.ask(Answers.list, "GET", `${agent}/fs/list?path=/tmp/platypus`);
        if (!entries.some((e) => e.name === "check.txt")) throw new Error("the new file is not listed");
        await s.call("DELETE", `${agent}/fs/remove?${q}`);
    },
    async terminal(s, agent) {
        const ws = new WebSocket(`${s.url.replace("https", "wss")}/api/v1${agent}/terminal/ws`, ["tty", `Bearer.${s.token}`]);
        ws.binaryType = "arraybuffer";
        let shell = "", out = "";
        try {
            await new Promise<void>((resolve, reject) => {
                setTimeout(() => reject(new Error(`no answer from the shell: ${out.slice(0, 200)}`)), 15000).unref();
                ws.onopen = () => ws.send(new TextEncoder().encode(`1${JSON.stringify({ columns: 100, rows: 30 })}`));
                ws.onclose = (e) => reject(new Error(`closed: ${e.code} ${e.reason}`));
                // The echo of the input holds the sum, the answer its result.
                ws.addEventListener("message", () => ws.send(new TextEncoder().encode("0echo tty-$((40+2)); test -t 0 && echo is-a-$((1))-tty\n")), { once: true });
                ws.onmessage = ({ data }) => {
                    const text = new TextDecoder().decode(data);
                    // Servers before v2.0.0 do not name the shell.
                    if (text[0] === "4") shell = text.slice(1);
                    else out += text.slice(1);
                    if (out.includes("tty-42") && out.includes("is-a-1-tty")) resolve();
                };
            });
        } finally {
            ws.close();
        }
        return shell && `started ${shell}`;
    },
};

// A change of a watched file is found, with the line that is new. The first look
// also says which files are as a package delivers them.
async function fileIntegrity(s: Server, host: Host, sh: Shell) {
    const route = `${s.project}/hosts/${host.id}/file-integrity`, file = "/etc/profile.d/matrix.sh";
    const look = () => s.call("POST", `${route}/refresh`, {});
    await sh(`mkdir -p /etc/profile.d && echo '# first' > ${file}`);
    await look();
    const files: z.infer<typeof Answers.watched>["files"] = [];
    for (let cursor: string | undefined = ""; cursor !== undefined;) {
        const page: z.infer<typeof Answers.watched> = await s.ask(Answers.watched, "GET", `${route}/files?limit=100${cursor && `&cursor=${encodeURIComponent(cursor)}`}`);
        files.push(...page.files);
        cursor = page.next_cursor || undefined;
    }
    if (!files.some((f) => f.path === file)) throw new Error(`${file} is not among the ${files.length} watched files`);
    const packaged = files.filter((f) => f.package).length;
    if (!packaged) throw new Error(`no package is known for any of ${files.length} files`);
    await sh(`echo '# second' >> ${file}`);
    await look();
    const { changes } = await s.ask(Answers.changes, "GET", `${route}/changes?path=${encodeURIComponent(file)}`);
    const change = changes.find((c) => c.change === "changed" && c.review === "open");
    if (!change) throw new Error("the change of a file was not noticed");
    const diff = await s.ask(Answers.diff, "GET", `${route}/changes/${change.id}/diff`);
    if (!JSON.stringify(diff.lines).includes("# second")) throw new Error(`the new line is not shown: ${diff.reason}`);
    return `${files.length} files, ${packaged} as their package delivers them`;
}

// Only for a processor: they take long, or end the agent.
const last: Record<string, (s: Server, agent: string, on: { sh: Shell; name: string; target: Machine }) => Promise<string | void>> = {
    async transfer(s, agent, { sh }) {
        const sum = (b: Buffer) => createHash("sha256").update(b).digest("hex");
        const file = randomBytes(20 << 20), q = "path=/tmp/platypus-transfer";
        const up = await s.raw("PUT", `${agent}/fs/upload?${q}&total_bytes=${file.length}`, file);
        if (!up.ok) throw new Error(`upload: ${up.status} ${(await up.text()).slice(0, 200)}`);
        if (!(await sh("sha256sum /tmp/platypus-transfer")).startsWith(sum(file))) throw new Error("the host has another checksum after the upload");
        const back = Buffer.from(await (await s.raw("GET", `${agent}/fs/read?${q}`)).arrayBuffer());
        if (sum(back) !== sum(file)) throw new Error(`another checksum after the download of ${back.length} bytes`);
        return "20 MiB up and down, same checksum";
    },
    async upgrade(s, agent, { sh, target }) {
        const r = await s.ask(Answers.upgrade, "POST", `${agent}/upgrade`, {});
        if (r.status === "failed") throw new Error(`${r.error_code}: ${r.error_message}`);
        await until("the new agent", 120, async () => (await sh("/usr/local/bin/platypus-agent --version")).includes(OFFERED) && exec(s, agent).then(() => true));
        const offered = createHash("sha256").update(readFileSync(s.agentFile("releases", OFFERED, target))).digest("hex");
        if (!(await sh("sha256sum /usr/local/bin/platypus-agent")).startsWith(offered)) throw new Error("the installed file is not the one that was offered");
        return `from ${INSTALLED} to ${OFFERED}`;
    },
    async stop(_s, _agent, { name }) {
        await docker("stop", "-t", "30", name);
        const code = await docker("inspect", name, "-f", "{{.State.ExitCode}}");
        if (code !== "0") throw new Error(`exit code ${code}`);
    },
};

class Skip extends Error {}

async function callPlugin(s: Server, host: Host, id: string, probe: Probe, cursor?: string): Promise<unknown> {
    const { results: [r] } = await s.ask(Answers.called, "POST", `${s.project}/agents/bulk/plugin_call`, {
        agent_ids: [host.agent_id], plugin_id: id, method: probe.method, payload: btoa(JSON.stringify({ ...probe.request, ...(cursor && { cursor }) })), timeout_ms: 60000,
    });
    if (!r.ok) throw new Error(r.error);
    const reply: unknown = JSON.parse(Buffer.from(r.payload ?? "", "base64").toString() || "{}"), error = inside(reply, "error");
    if (error) throw new Error(String(error));
    return reply;
}

async function plugin(s: Server, host: Host, id: string, probe: Probe, sh?: Shell) {
    const skip = sh && probe.seed && (await sh(probe.seed)).match(/^skip: (.*)$/m);
    if (skip) throw new Skip(skip[1]);
    if (probe.refresh) await s.call("POST", `${s.project}/hosts/${host.id}/${probe.refresh}`, {});
    let got: unknown, text = "", cursor: string | undefined;
    // A paged answer is read to its end: a first page may well be empty.
    for (let page = 0; page < 50; page++) {
        const reply: unknown = probe.read
            ? await s.call("GET", `${s.project}/hosts/${host.id}/${probe.read}${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ""}`)
            : await callPlugin(s, host, id, probe, cursor);
        text += JSON.stringify(reply);
        const part = dig(reply, probe.expect), next = inside(reply, "next_cursor");
        got = Array.isArray(got) ? got.concat(part ?? []) : part;
        cursor = typeof next === "string" ? next : undefined;
        if ((!probe.read && inside(reply, "done") !== false) || !cursor) break;
    }
    if (!filled(got)) throw new Error(`"${probe.expect}" is empty`);
    if (probe.contains && !text.includes(probe.contains)) throw new Error(`${probe.contains} is not in the answer`);
    return Array.isArray(got) ? `${got.length} ${probe.expect.split(".").at(-1)?.replaceAll("_", " ")}` : undefined;
}

// collect calls every plugin that passed once more, one after another: what a
// host costs whose data the server reads in full.
async function collect(s: Server, host: Host, plugins: SystemPlugin[], results: Results, sh: Shell) {
    const start = Date.now();
    for (const p of plugins) if (results[p.id]?.result === "pass") for (const probe of listOf(p.platforms.probe)) await plugin(s, host, p.id, probe);
    const seconds = Math.round((Date.now() - start) / 100) / 10;
    const status = await sh("cat /proc/1/status");
    const mb = (...names: string[]) => Math.round(names.reduce((n, name) => n + Number(must(status.match(new RegExp(`${name}:\\s+(\\d+)`)), name)[1]), 0) / 1024);
    // held_mb is what the system cannot drop and read from the file again.
    return { seconds, peak_mb: mb("VmHWM"), held_mb: mb("RssAnon", "RssShmem") };
}

const nameOf = (target: Machine) => `platypus-matrix-${target.id}`;
const platformOf = (target: Machine) => (archs ? ["--platform", target.platform ?? `linux/${target.id}`] : []);

// prepare makes the image of a target, with its packages.
async function prepare(target: Machine) {
    const name = nameOf(target);
    try {
        await docker("run", "--name", name, ...platformOf(target), ...parseJson(z.array(z.string()), process.env.MATRIX_DOCKER_ARGS ?? "[]", "MATRIX_DOCKER_ARGS"), target.image,
            "sh", "-c", `set -e\n${process.env.MATRIX_PRE ?? ""}\n${target.setup}\n${STORAGE}`);
        await docker("commit", name, `${name}:prepared`);
    } finally {
        await docker("rm", "-f", name);
    }
}

// start runs an agent in a container of a prepared target.
async function start(s: Server, target: Machine, name: string, binary: string) {
    const { token } = await s.ask(Answers.token, "POST", `${s.project}/pat-tokens`, { description: name, ttl_seconds: 3600, max_uses: 1 });
    const trust = await s.ask(Answers.trust, "GET", "/install/trust");
    const env = { PLATYPUS_INSTALL_TOKEN: token, PLATYPUS_SERVER_KEY: trust.server_key, PLATYPUS_TLS_CA: btoa(trust.tls_ca_pem ?? "") };
    await docker("create", "--name", name, ...platformOf(target), "--hostname", name, "--cap-add", "NET_ADMIN", "--cap-add", "SYS_ADMIN", ...Object.entries(env).flatMap(([k, v]) => ["-e", `${k}=${v}`]),
        `${nameOf(target)}:prepared`, "/usr/local/bin/platypus-agent", "--server", `${s.host}:${PORT}`, "--data-dir", "/var/lib/platypus");
    await docker("cp", binary, `${name}:/usr/local/bin/platypus-agent`);
    await docker("start", name);
}

// hostOf waits until the agent of a container is known, by its host name.
const hostOf = (s: Server, name: string, seconds: number, is = (h: Host) => Boolean(h.agent_id)) => until("the host", seconds, async () =>
    (await s.ask(Answers.hosts, "GET", `${s.project}/hosts?q=${name}`)).hosts?.find((h) => h.hostname === name && is(h)));

// The last line of what a program wrote about its error, or the first of the error.
const why = (e: unknown) => { const wrote = inside(e, "stderr"); return (typeof wrote === "string" && wrote.trim().split("\n").at(-1)) || reason(e).split("\n")[0]; };

// checker records what a check returns or throws, and returns that.
const checker = (who: string, results: Results) => async (key: string, fn: () => Promise<string | void>) => {
    let result: Result;
    try {
        const detail = await fn();
        result = { result: "pass", ...(detail && { detail }) };
    } catch (e) {
        result = { result: e instanceof Skip ? "skip" : "fail", detail: why(e)?.slice(0, 240) };
    }
    results[key] = result;
    console.log(`${who.padEnd(7)} ${result.result}  ${key}  ${result.detail ?? ""}`);
    return result;
};

async function testTarget(s: Server, target: Machine) {
    const name = nameOf(target);
    const sh: Shell = (script) => docker("exec", name, "sh", "-ec", script);
    const results: Results = {}, patience = target.emulated ? 4 : 1;
    const check = checker(target.id, results);
    try {
        await start(s, target, name, s.agentFor(target));
        const release = await sh('. /etc/os-release; echo "$PRETTY_NAME"');
        const digest = await docker("image", "inspect", target.image, "-f", "{{index .RepoDigests 0}}");

        const plugins = systemPlugins().filter((p) => p.platforms.probe && (!p.os.length || p.os.includes("linux")));
        const host = await hostOf(s, name, 60 * patience);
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
                const result = await check(p.id, async () => {
                    if (p.platforms.optional) await s.call("POST", `${agent}/plugins/install_system`, {
                        plugin_id: p.id, version: p.version, granted_capabilities: Object.keys(p.manifest.capabilities ?? {}),
                    });
                    const details: (string | undefined)[] = [];
                    for (const probe of listOf(p.platforms.probe)) details.push(await plugin(s, host, p.id, probe, sh));
                    return details.filter(Boolean).join(", ");
                });
                result.version = p.version;
            }
        }
        await check("core.file-integrity", () => fileIntegrity(s, host, sh));
        // Last, since the first record takes up to two minutes.
        await check("core.usage", () => until("a record of the usage", 180, async () => {
            const { points } = await s.ask(Answers.metrics, "GET", `${s.project}/hosts/${host.id}/metrics`);
            const last = points.at(-1);
            return last?.cpu && last.memory ? `${last.memory.avg.toFixed(0)} % memory` : undefined;
        }));
        if (!archs) return { release, image: digest, results };
        const collection = await collect(s, host, plugins, results, sh);
        for (const [key, fn] of Object.entries(last)) await check(`core.${key}`, () => fn(s, agent, { sh, name, target }));
        return { release, image: digest, emulated: target.emulated, collection, results };
    } finally {
        if (process.env.KEEP) console.log(`  kept container ${name}`);
        else try { await docker("rm", "-f", name); await docker("rmi", `${name}:prepared`); } catch { /* never started */ }
    }
}

const prettyName = (osRelease: string) => must(osRelease.match(/^PRETTY_NAME="?([^"\n]*)/m)?.[1], "PRETTY_NAME");

// testVersions is one agent with one server, of which one may be older.
async function testVersions(s: Server, target: Machine, name: string, binary: string) {
    const results: Results = {}, check = checker(name, results);
    let release: string;
    try {
        await start(s, target, name, binary);
        release = prettyName(await docker("exec", name, "cat", "/etc/os-release"));
        await check("approve", async () => {
            const { id } = await hostOf(s, name, 60, (h) => h.approval_status === "pending");
            await s.call("POST", `${s.project}/hosts/${id}/approve`, {});
        });
        const host = await hostOf(s, name, 90, (h) => Boolean(h.agent_id && h.online));
        const agent = `${s.project}/agents/${host.agent_id}`;
        let have: string[] = [];
        await check("link", () => until("the plugins to be installed", 120, async () => {
            const { plugins } = await s.ask(Answers.plugins, "GET", `${agent}/plugins`), before = have.length;
            have = (plugins ?? []).flatMap((p) => p.plugin_id ?? p.id ?? []);
            await sleep(3000);
            return have.length > 0 && have.length === before && `linked, ${have.length} plugins installed`;
        }));
        for (const [key, fn] of Object.entries(core)) await check(key, () => fn(s, agent));
        // The probes are for the newest routes, so only the call itself counts.
        const answers: Record<string, string> = {};
        for (const p of systemPlugins()) for (const probe of have.includes(p.id) && !p.platforms.needs?.includes("systemd") ? listOf(p.platforms.probe) : []) {
            if (probe.refresh) await s.call("POST", `${s.project}/hosts/${host.id}/${probe.refresh}`, {}).then(() => { answers[p.id] = "yes"; }, () => {});
            answers[p.id] ??= await callPlugin(s, host, p.id, probe).then(() => "yes", reason);
        }
        await check("plugins", async () => {
            const wrong = Object.entries(answers).filter(([, a]) => a !== "yes").map(([id, a]) => `${short(id)}: ${a}`);
            const all = Object.keys(answers).length;
            if (wrong.length || !all) throw new Error(`${all - wrong.length} of ${all} answered; ${wrong.join("; ")}`);
            return `${all} plugins answered`;
        });
    } finally {
        if (process.env.KEEP) console.log(`  kept container ${name}`);
        else await docker("rm", "-f", name).catch(() => {});
    }
    return { release, results };
}

const { targets, architectures } = readPlatforms();
const archs = process.argv[2] === "--arch";
const versions = process.argv[2] === "--versions";
const programs = process.argv[2] === "--programs", pairs = versions || programs;
const only = pairs ? ["debian"] : process.argv.slice(archs ? 3 : 2);
const INSTALLED = "0.0.1", OFFERED = "0.0.2";
const host = await docker("version", "-f", "{{.Server.Arch}}");
const emulated = (arch: string) => arch !== host && !(arch === "386" && host === "amd64");
const machines: Machine[] = archs ? architectures.map((a) => ({ ...a, emulated: emulated(a.id) })) : targets.flatMap(({ id, image, setup = "" }) => (image ? [{ id, image, setup }] : []));
const unknown = only.filter((name) => !machines.some((t) => t.id === name));
if (unknown.length) {
    console.error(`no image in website/data/platforms.yaml for ${unknown.join(", ")}: choose from ${machines.map((t) => t.id).join(", ")}`);
    process.exit(2);
}
const chosen = machines.filter((t) => !only.length || only.includes(t.id));
const all = readResults(OUT);
const save = () => writeFileSync(OUT, JSON.stringify(all, null, 2) + "\n");
let server = new Server();
process.on("exit", () => server.stop());
const about = {
    environment: "container" as const,
    arch: host,
    date: new Date().toISOString().slice(0, 10),
    commit: execFileSync("git", ["-C", REPO, "rev-parse", "--short=12", "HEAD"], { encoding: "utf8" }).trim(),
    by: "website/scripts/test-platforms.ts",
};
// withServer runs one server and stops it, so that the next one gets the port.
async function withServer(folder: string, fn: () => Promise<void>) {
    await server.start(folder);
    await fn();
    const gone = once(must(server.proc, "the server"), "exit");
    server.stop();
    await gone;
    server = new Server();
}
if (versions) {
    const [tag, folder] = process.argv.slice(3), target = must(chosen[0], "the container");
    const sides = [{ version: must(tag, "the tag of the release"), folder: path.resolve(must(folder, "the folder of the release")) }, { version: "main", folder: BUILD }];
    await prepare(target);
    for (const to of sides) await withServer(to.folder, async () => {
        for (const from of sides) {
            const tested = await testVersions(server, target, `matrix-${from.version}-${to.version}`.replaceAll(".", "-"), path.join(from.folder, "platypus-agent"));
            all.versions = [...all.versions.filter((v) => v.agent !== from.version || v.server !== to.version), { agent: from.version, server: to.version, ...about, ...tested }];
            save();
        }
    });
    await docker("rmi", `${nameOf(target)}:prepared`);
    process.exit(0);
}
if (programs) {
    const target = must(chosen[0], "the container"), { dir, manifest } = must(systemPlugins()[0], "a system plugin");
    const release = prettyName(readFileSync("/etc/os-release", "utf8"));
    await prepare(target);
    for (const arch of targetsOf("platypus-server").flatMap((t) => { const [os, arch] = t.split("_"); return os === "linux" && arch ? [arch] : []; })) {
        const folder = mkdtempSync(path.join(tmpdir(), "platypus-programs-"));
        for (const what of ["server", "cli"]) await run("go", ["build", "-trimpath", "-o", path.join(folder, `platypus-${what}`), `./cmd/platypus-${what}`], { cwd: REPO, env: { ...process.env, CGO_ENABLED: "0", GOOS: "linux", GOARCH: arch } });
        const its = { release, emulated: emulated(arch), ...about, environment: "host" as const, arch };
        await withServer(folder, async () => { all.programs[`server/linux/${arch}`] = { ...its, results: (await testVersions(server, target, `matrix-server-${arch}`, path.join(BUILD, "platypus-agent"))).results }; });
        const results: Results = {};
        await checker(`cli-${arch}`, results)("verify", async () => { await run(path.join(folder, "platypus-cli"), ["plugin", "verify", "--pub", path.join(EMBEDDED, "publisher.pub"), "--manifest", path.join(dir, "plugin.yaml"), "--wasm", path.join(dir, manifest.runtime.entry)]); });
        all.programs[`cli/linux/${arch}`] = { ...its, results };
        save();
        rmSync(folder, { recursive: true });
    }
    await docker("rmi", `${nameOf(target)}:prepared`);
    process.exit(0);
}
await server.start();
let broken = 0;
const prepared = new Map(chosen.map((t) => [t, prepare(t).then(() => undefined, (e: unknown) => ({ e }))]));
const test = async (t: Machine) => {
    try {
        const failed = await prepared.get(t);
        if (failed) throw failed.e;
        all[archs ? "agents" : "runs"][archs ? `linux/${t.id}` : t.id] = { ...(await testTarget(server, t)), ...about, ...(archs && { arch: t.id }) };
        save();
    } catch (e) {
        broken++;
        console.error(`${t.id}: not tested, the earlier result stays: ${reason(e)}`);
    }
};
// One processor after another and alone, since their time is measured.
if (archs) await Promise.all(prepared.values());
if (archs) for (const t of chosen) await test(t);
else await Promise.all(chosen.map(test));
process.exit(broken ? 1 : 0);
