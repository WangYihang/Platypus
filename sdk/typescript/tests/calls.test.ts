// The calls of Client, without a server: sdk/calls.json, which every client has to pass.
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { inspect } from "node:util";

import { Ambiguous, ApiError, Client, FilterError, NotRun } from "../src/index.ts";
import { Host } from "../src/hosts.ts";
import { Task } from "../src/tasks.ts";
import { type Asked, Fake, inOrder, readCases, type Said } from "./fake.ts";

interface Args {
    project?: string; tags?: string[]; text?: string; status?: string; all?: boolean; name: string; command: [string, ...string[]]; id: string; ids: string[];
    state?: string; severity?: string; kind?: string; host?: string; tag?: string; path: string; content: string; exists?: string; replace?: boolean;
    os: "linux"; skip_tls_verify?: boolean;
}
interface Case {
    name: string; call: string; args?: Args; projects?: object[]; answers?: Said[]; requests?: Asked[];
    result?: unknown; error?: string; error_has?: string[];
}

const host = (c: Client) => new Host(c, { id: "h1", agent_id: "a1", hostname: "web-1", online: true } as ConstructorParameters<typeof Host>[1]);
const task = (c: Client) => new Task(c, { id: "t1", kind: "exec", counts: {} } as ConstructorParameters<typeof Task>[1]);

const calls: Record<string, (c: Client, a: Args, local: string) => unknown> = {
    projects: (c) => c.projects(),
    hosts: (c, { tags, text, status }) => c.hosts({ tags, text, status }),
    host: (c, a) => c.host(a.name),
    exec: (c, { tags, text, status, all, command }) => c.exec({ tags, text, status, all }, ...command),
    task: (c, a) => c.task(a.id),
    tasks: (c) => c.tasks(),
    "task.results": (c) => task(c).results(),
    "task.cancel": (c) => task(c).cancel(),
    "task.retry": (c) => task(c).retry(),
    alerts: (c, a) => c.alerts(a),
    acknowledge: (c, a) => c.acknowledge(...a.ids.map((id) => ({ id }))),
    problems: (c, a) => c.problems(a),
    install_command: (c, a) => c.installCommand(a.os, { skipTlsVerify: a.skip_tls_verify }),
    "host.exec": (c, a) => host(c).exec(...a.command),
    "host.files": (c, a) => host(c).files(a.path),
    "host.read_file": async (c, a) => Buffer.from(await host(c).readFile(a.path)).toString(),
    "host.upload": (c, a, local) => {
        writeFileSync(local, a.content);
        return host(c).upload(local, a.path, { replace: a.replace });
    },
    "host.download": (c, a, local) => {
        if (a.exists !== undefined) writeFileSync(local, a.exists);
        return host(c).download(a.path, local, { replace: a.replace });
    },
};

function kindOf(e: unknown): string {
    if (e instanceof ApiError) return e.code ?? "";
    for (const [kind, type] of [["ambiguous", Ambiguous], ["filter", FilterError], ["not_run", NotRun]] as const) if (e instanceof type) return kind;
    return (e as NodeJS.ErrnoException).code === "EEXIST" ? "exists" : "other";
}

/** A value as the file has it: hostId is host_id. */
function plain(v: unknown): unknown {
    if (Array.isArray(v)) return v.map(plain);
    if (typeof v !== "object" || v === null) return v;
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k.replace(/[A-Z]/g, (c) => `_${c.toLowerCase()}`), plain(x)]));
}

/** got has everything that want has. */
function covers(got: unknown, want: unknown): boolean {
    if (want === undefined || want === null) return true;
    if (Array.isArray(want)) return Array.isArray(got) && got.length === want.length && want.every((w, i) => covers(got[i], w));
    if (typeof want !== "object") return got === want;
    const fields = Object.entries(want), of = got as Record<string, unknown> | undefined;
    return typeof of === "object" && (fields.length > 0 || Object.keys(of).length === 0) && fields.every(([k, w]) => k in of && covers(of[k], w));
}

async function collect(v: unknown): Promise<unknown> {
    const value = await v;
    if (typeof value === "object" && value !== null && Symbol.asyncIterator in value) return Array.fromAsync(value as AsyncIterable<unknown>);
    return value;
}

for (const c of readCases<Case>("calls.json")) {
    test(c.name, async (t) => {
        const args = c.args ?? ({} as Args);
        const dir = mkdtempSync(join(tmpdir(), "platypus-"));
        t.after(() => rmSync(dir, { recursive: true }));
        const local = join(dir, "local");
        const fake = new Fake(c.answers, args.project);
        if (c.projects) fake.projects = c.projects;
        const call = calls[c.call];
        assert(call, `no call ${c.call}`);
        let result: unknown, error = "", text = "";
        try {
            result = plain(await collect(call(fake.client, args, local)));
        } catch (e) {
            [error, text] = [kindOf(e), String(e)];
        }
        if (c.call === "host.download") {
            result = existsSync(local) ? readFileSync(local, "utf8") : { missing: true };
            assert.deepEqual(readdirSync(dir).filter((name) => name !== "local"), []);
        }
        assert.equal(error, c.error ?? "", text);
        for (const part of c.error_has ?? []) assert(text.includes(part), text);
        assert(covers(result, c.result), `${inspect(result)}\nwant ${inspect(c.result)}`);
        assert.deepEqual(fake.requests, (c.requests ?? []).map((r) => ({ ...r, do: r.do.replace(/ (.*)/, (_, path: string) => ` ${inOrder(path)}`) })));
        assert.equal(fake.answers.length, 0, "answers that were not asked for");
    });
}

test("from the environment", (t) => {
    const names = ["PLATYPUS_SERVER", "PLATYPUS_TOKEN", "PLATYPUS_PROJECT", "PLATYPUS_CA"];
    const before = names.map((name) => process.env[name]);
    t.after(() => names.forEach((name, i) => (before[i] === undefined ? delete process.env[name] : (process.env[name] = before[i]))));
    for (const name of names) delete process.env[name];
    assert.throws(() => new Client(), /PLATYPUS_SERVER/);
    process.env.PLATYPUS_SERVER = "https://platypus.test";
    process.env.PLATYPUS_TOKEN = "pat_env";
    new Client({ address: undefined });
    assert.throws(() => new Client({ address: "https://other.test" }), /PLATYPUS_SERVER/, "the token must not go to another server");
    process.env.PLATYPUS_CA = "/no/such/file";
    assert.throws(() => new Client(), /ENOENT/);
    process.env.PLATYPUS_CA = "/dev/null"; // the public authorities are not what was asked for
    assert.throws(() => new Client(), /no certificate/);
    assert.throws(() => new Client({ address: "https://platypus.test", token: "pat_x", ca: "" }), /no certificate/);
});

test("printing shows no token", () => {
    const { client } = new Fake();
    assert(!inspect([client, host(client), task(client)], { depth: 9, showHidden: true }).includes("pat_x"));
});

test("a project that was not reached is asked for again", async () => {
    const fake = new Fake([{ status: 200, body: { hosts: [] } }], "");
    const { projects } = fake;
    fake.projects = [];
    await assert.rejects(fake.client.projectId(), /no project/);
    fake.projects = projects;
    assert.equal(await fake.client.projectId(), "p1");
});
