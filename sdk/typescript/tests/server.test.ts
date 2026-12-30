// Needs a server with one agent on this computer: `task test -- python` starts
// them and runs this. The agent sees the same files.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, symlinkSync, writeFileSync } from "node:fs";
import { once } from "node:events";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test, type TestContext } from "node:test";
import { fileURLToPath } from "node:url";

import { WebSocket } from "ws";

import { readReference } from "../../../desktop/frontend/src/lib/apiReference.ts";
import { Answer, nodeTransport } from "../src/api/transport.ts";
import { Client, type ClientOptions, ConnectionFailed, isCode, NotRun, TerminalError } from "../src/index.ts";

const { PLATYPUS_URL: address = "", PLATYPUS_SESSION: token, PLATYPUS_CA: caFile = "" } = process.env;
const ca = address && readFileSync(caFile, "utf8");
const connect = (options: ClientOptions = {}) => new Client({ address, token, ca, ...options });
const online = async (client = connect()) => {
    const [host] = await Array.fromAsync(client.hosts({ status: "online" }));
    assert(host);
    return host;
};
const folder = (t: TestContext) => {
    const dir = mkdtempSync(join(tmpdir(), "platypus-"));
    t.after(() => rmSync(dir, { recursive: true }));
    return dir;
};
const server = (name: string, run: (t: TestContext) => Promise<void>) => test(name, { skip: address ? false : "PLATYPUS_URL is not set: task test -- python" }, run);

server("projects and hosts", async () => {
    const client = connect(), host = await online();
    const [project = ""] = await client.projects();
    assert.equal((await client.project(project).host(host.name)).id, host.id);
    assert.equal((await client.host(host.id)).id, host.id);
    assert(host.lastSeen && Math.abs(Date.now() - host.lastSeen.getTime()) < 3_600_000);
    await assert.rejects(client.host("nobody"), (e) => isCode(e, "not_found"));
    await assert.rejects(client.project("nothing").host(host.id), (e) => isCode(e, "not_found"));
    assert.deepEqual(await Array.fromAsync(client.hosts({ tags: ["no-such-tag"] })), []);
});

server("a certificate that is not trusted", async () => {
    const started = Date.now();
    await assert.rejects(connect({ ca: undefined }).projects(), (e) => e instanceof ConnectionFailed && /certificate/.test(e.message));
    assert(Date.now() - started < 900, "it was tried again");
});

server("exec", async () => {
    const host = await online();
    const { ok, exitCode, stdout, stderr } = await host.exec("sh", "-c", "echo out; echo err >&2; exit 3");
    assert.deepEqual({ ok, exitCode, stdout, stderr }, { ok: false, exitCode: 3, stdout: "out\n", stderr: "err\n" });
    await assert.rejects(host.exec("/no/such/program"), NotRun);
});

server("tasks", async () => {
    const client = connect(), host = await online();
    const started = await client.exec({ status: "online" }, "sh", "-c", "printf %020000d 0; echo err >&2; exit 3");
    const [r, ...others] = await Array.fromAsync(started.results());
    assert(r && others.length === 0);
    assert.deepEqual([r.hostId, r.ok, r.state, r.exitCode, r.stderr, r.truncated, r.stdout.length], [host.id, false, "failed", 3, "err\n", true, 16 << 10]);
    const task = await client.task(started.id);
    assert(task.finished && task.counts.failed === 1);
    const again = await task.retry();
    await again.cancel();
    assert.equal((await Array.fromAsync(again.results())).length, 1);
    assert((await Array.fromAsync(client.tasks())).some((x) => x.id === again.id));
});

server("a terminal", async () => {
    const host = await online();
    const terminal = await host.terminal(100, 30, { shell: "/bin/sh" });
    assert.equal(terminal.shell, "/bin/sh");
    let output = "";
    const until = async (text: string) => {
        while (!output.includes(text)) output += (await terminal.read()) ?? assert.fail(`the shell ended: ${output}`);
        output = "";
    };
    await terminal.write("PS1=; cd /tmp\r");
    await terminal.write("pwd; stty size; printf 'gr\\303\\274n\\n'\r"); // the same shell, so the same folder
    await until("/tmp\r\n30 100\r\ngrün\r\n");
    await terminal.resize(80, 24);
    await terminal.write("stty size\r");
    await until("24 80\r\n");
    await terminal.write("echo star''ted; sleep 60\r");
    await until("started\r\n");
    await terminal.write("\x03");
    await terminal.write("exit 7\r");
    for await (const text of terminal) output += text;
    assert.equal(terminal.exitCode, 7, output);
    await assert.rejects(host.terminal(80, 24, { shell: "/no/such/shell" }), TerminalError);
});

server("copies", async (t) => {
    const host = await online(), dir = folder(t);
    const [local, remote, back, link] = ["local", "remote", "back", "link"].map((name) => join(dir, name)) as [string, string, string, string];
    const content = Buffer.alloc(10 << 20, Buffer.of(0, 255, 97, 10, 7)); // two parts, and no text
    writeFileSync(local, content);
    await host.upload(local, remote);
    await assert.rejects(host.upload(local, remote), (e) => isCode(e, "already_exists"));
    await host.upload(local, remote, { replace: true });
    await host.download(remote, back);
    assert(content.equals(readFileSync(back)) && content.equals(await host.readFile(remote)));
    await assert.rejects(host.download(remote, back), { code: "EEXIST" });
    await assert.rejects(host.readFile(join(dir, "none")));
    // What replaces a file keeps the link to it and its permissions.
    writeFileSync(back, "old");
    chmodSync(back, 0o640);
    symlinkSync(back, link);
    await host.download(remote, link, { replace: true });
    assert.equal(statSync(link).size, content.length);
    assert.equal(statSync(back).mode & 0o777, 0o640);
});

server("copies go on: the answer to a part is lost, and a download breaks off", async (t) => {
    const lost: string[] = [];
    const real = nodeTransport(new URL(address), ca, 60);
    const client = connect({
        transport: async (r) => {
            const answer = await real(r);
            const kind = r.method === "PUT" ? "upload" : r.path.includes("/fs/read") ? "download" : "";
            if (!kind || lost.includes(kind)) return answer;
            lost.push(kind);
            if (kind === "upload") {
                answer.close();
                throw new ConnectionFailed("reset");
            }
            return new Answer(answer.status, answer.headers, breaksOff(answer, 1 << 20));
        },
    });
    const dir = folder(t), host = await online(client);
    const content = Buffer.alloc(10 << 20, "0123456789");
    writeFileSync(join(dir, "local"), content);
    await host.upload(join(dir, "local"), join(dir, "remote"));
    await host.download(join(dir, "remote"), join(dir, "back"));
    assert.deepEqual(lost, ["upload", "download"]);
    assert(content.equals(readFileSync(join(dir, "back"))));
    const { items } = await client.api.listTransfers(await client.projectId(), { direction: "download", q: dir });
    assert.deepEqual(items?.map((x) => [x.status, x.bytes_transferred]), [["done", content.length]]);
});

async function* breaksOff(answer: Answer, after: number) {
    let n = 0;
    for await (const chunk of answer) {
        yield chunk;
        if ((n += chunk.length) >= after) throw new Error("reset");
    }
}

server("small files and directories", async (t) => {
    const host = await online(), dir = folder(t);
    writeFileSync(join(dir, "empty"), "");
    await host.upload(join(dir, "empty"), join(dir, "copy"));
    assert.equal((await host.readFile(join(dir, "copy"))).length, 0);
    mkdirSync(join(dir, "many"));
    for (let i = 0; i < 205; i++) writeFileSync(join(dir, "many", `${i}`), ""); // two pages
    assert.equal((await Array.fromAsync(host.files(join(dir, "many")))).length, 205);
    const files = await Array.fromAsync(host.files(dir));
    assert.deepEqual(files.map((f) => [f.name, f.isDir]).sort(), [["copy", false], ["empty", false], ["many", true]]);
    assert(files.every((f) => Math.abs(Date.now() - f.modified.getTime()) < 3_600_000));
});

server("alerts and problems", async () => {
    const client = connect(), { name } = await online();
    await Array.fromAsync(client.alerts({ state: "open", severity: "critical,high", host: name }));
    await assert.rejects(Array.fromAsync(client.alerts({ state: "nonsense" })), (e) => isCode(e, "invalid_argument"));
    await assert.rejects(client.acknowledge({ id: "nothing" }), (e) => isCode(e, "not_found")); // there is none on a fresh server
    await Array.fromAsync(client.problems({ kind: "services,backups", severity: "high", host: name, tag: "role" }));
});

server("the command that installs the agent", async () => {
    const client = connect(), strict = await client.installCommand("linux");
    assert(strict.includes("curl ") && strict.includes("--cacert") && !strict.includes(" -k "), strict);
    assert((await client.installCommand("linux", { skipTlsVerify: true })).includes(" -k "));
});

server("the example with a terminal in a page", async (t) => {
    const { name } = await online();
    const example = spawn(process.execPath, ["--conditions=platypus-source", fileURLToPath(new URL("../examples/web-terminal.ts", import.meta.url)), name], {
        env: { ...process.env, PLATYPUS_SERVER: address, PLATYPUS_TOKEN: token }, stdio: ["ignore", "pipe", "inherit"],
    });
    t.after(() => example.kill());
    const [line] = (await once(example.stdout, "data")) as [Buffer];
    const { host, hash } = new URL(line.toString().trim());
    assert.match(await (await fetch(`http://${host}/`)).text(), /xterm/);
    const [refused] = (await once(new WebSocket(`ws://${host}`, "0".repeat(32)), "error")) as [Error];
    assert.match(refused.message, /401/);
    const page = new WebSocket(`ws://${host}`, hash.slice(1));
    let output = "";
    page.on("message", (data) => (output += data));
    await once(page, "open");
    page.send("echo early; exit 5\r"); // before the shell runs
    const [, reason] = (await once(page, "close")) as [number, Buffer];
    assert.equal(reason.toString(), "the shell ended with 5");
    assert.match(output, /early\r\n/);
});

server("examples", async (t) => {
    const client = connect(), host = await online(), cwd = folder(t);
    await client.api.setHostTag(await client.projectId(), host.id, { key: "typescript", value: "yes" });
    const run = (name: string, ...args: string[]) => execFileSync(
        process.execPath,
        ["--conditions=platypus-source", fileURLToPath(new URL(`../examples/${name}`, import.meta.url)), ...args],
        { encoding: "utf8", cwd, env: { ...process.env, PLATYPUS_SERVER: address, PLATYPUS_TOKEN: token } },
    );
    assert(run("list-hosts.ts").includes(`${host.name} online`));
    assert.equal(run("run-command.ts", "typescript=yes", "echo", "hello from the host"), `== ${host.name}: succeeded\nhello from the host\n`);
    run("findings.ts");
    await client.api.setHostTag(await client.projectId(), host.id, { key: "role", value: "web" });
    const out = run("guide.ts", host.name);
    assert(out.startsWith("0 ") && out.includes(`${host.name} succeeded `) && out.includes("Filesystem"), out);
    rmSync(join(cwd, "hosts.txt"));
    const shown = run("reference.ts", host.name);
    assert(shown.includes(`${host.name} linux`) && shown.includes("curl "), shown);
});

// As they are in the API reference, with what a reader puts into the variables.
server("the curl commands of the API reference", async (t) => {
    const client = connect(), host = await online(), cwd = folder(t);
    const all = readReference(JSON.parse(readFileSync(new URL("../../../docs/swagger.json", import.meta.url), "utf8"))).flatMap((g) => g.operations);
    const env = { ...process.env, SERVER: address, TOKEN: token, PROJECT: await client.projectId(), HOST: host.id, AGENT: host.agentId, CURL_CA_BUNDLE: caFile };
    const run = (id: string) => execFileSync("sh", ["-c", all.find((o) => o.id === id)!.samples[0]!.source], { encoding: "utf8", cwd, env });
    assert.match(run("get_version"), /"version"/);
    for (const id of ["list_projects", "list_hosts", "get_host", "fs_list", "list_alerts"]) assert(JSON.parse(run(id)), id);
    assert.equal(JSON.parse(run("exec")).exit_code, 0);
    run("set_host_tag");
    assert.equal((await client.host(host.id)).tags.env, "prod");
    assert(JSON.parse(run("create_alert_rule")).id);
    run("build_crl");
    assert(statSync(join(cwd, "answer")).size > 0);
});
