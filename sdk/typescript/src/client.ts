import { X509Certificate } from "node:crypto";
import { readFileSync } from "node:fs";

import { type Alert, type AlertFilter, newAlert, newProblem, type Problem, type ProblemFilter } from "./alerts.ts";
import { checkAddress, Http, pages } from "./api/http.ts";
import { Operations } from "./api/operations.gen.ts";
import { nodeTransport, type Transport } from "./api/transport.ts";
import { nodeOpen, type Socket } from "./api/websocket.ts";
import type * as t from "./api/types.gen.ts";
import { Ambiguous, notFound, notPlatypus, PlatypusError } from "./errors.ts";
import { check, checkForMany, describe, type Filter, type FilterForMany, values } from "./filter.ts";
import { EXEC_TIMEOUT_MS, Host } from "./hosts.ts";
import { Task } from "./tasks.ts";

const PAGE = 200; // the most that the server gives

export interface ClientOptions {
    /** https://platypus.example.com. With it, nothing is read from the environment. */
    address?: string;
    /** A personal access token (pat_...). */
    token?: string;
    /** Name or ID; not needed if the token sees only one. */
    project?: string;
    /** The server's certificate authority (PEM), if it is not a public one. */
    ca?: string;
    /** Seconds without a sign of the server; 330 without it, as a command may take 5 minutes. */
    timeout?: number;
    /** How often to repeat a call that is safe to repeat; 3 without it. */
    retries?: number;
    /** Replaces how requests are sent. ca and timeout are then up to it, and there are no terminals. */
    transport?: Transport;
}

/** Works with one project of one server. */
export class Client {
    /** Every operation of the REST API. */
    readonly api: Operations;
    readonly #http: Http;
    readonly #address: URL;
    readonly #project: string;
    #projectId: Promise<string> | undefined;

    /**
     * Without an address and a token it takes them from PLATYPUS_SERVER and
     * PLATYPUS_TOKEN, and the project and the file of a certificate authority from
     * PLATYPUS_PROJECT and PLATYPUS_CA. It sends nothing yet.
     */
    constructor(options?: ClientOptions);
    /** @internal */
    constructor(from: Client, project: string);
    constructor(from: ClientOptions | Client = {}, project = "") {
        if (from instanceof Client) {
            this.api = from.api;
            this.#http = from.#http;
            this.#address = from.#address;
            this.#project = project;
            return;
        }
        const o = from.address || from.token ? from : { ...fromEnvironment(), ...set(from) };
        if (!o.address || !o.token) throw new PlatypusError("no server: set PLATYPUS_SERVER and PLATYPUS_TOKEN, or give an address and a token");
        this.#address = checkAddress(o.address);
        this.#project = o.project ?? "";
        const { ca, timeout = 330, retries = 3 } = o;
        if (ca !== undefined) checkCertificate(ca);
        const open = o.transport ? undefined : nodeOpen(this.#address, ca, timeout);
        this.#http = new Http(o.transport ?? nodeTransport(this.#address, ca, timeout), open, o.token, retries);
        this.api = new Operations(this.#http);
    }

    /** @internal */
    async openTerminal(agentId: string, query: { shell?: string; container?: string }): Promise<Socket> {
        const [project, agent] = [await this.projectId(), agentId].map(encodeURIComponent);
        return this.#http.open(`/api/v1/projects/${project}/agents/${agent}/terminal/ws`, query);
    }

    /** The names of the projects that the token sees. */
    async projects(): Promise<string[]> {
        return ((await this.api.listProjects()).projects ?? []).map((p) => p.name);
    }

    /** The same client for another project, by name or ID. Whether there is one shows at the first call. */
    project(name: string): Client {
        return new Client(this, name);
    }

    /** The ID of the client's project, for the operations of api. */
    projectId(): Promise<string> {
        this.#projectId ??= this.api.listProjects().then(({ projects }) => pickProject(projects ?? [], this.#project));
        this.#projectId.catch(() => (this.#projectId = undefined)); // the next call asks again
        return this.#projectId;
    }

    /** The hosts that match, ordered by name. */
    async *hosts(filter: Filter = {}): AsyncGenerator<Host> {
        check(filter);
        for await (const h of this.#listHosts(filter)) yield new Host(this, h);
    }

    async *#listHosts({ tags, text, status }: Filter): AsyncGenerator<t.HostResponse> {
        const project = await this.projectId();
        const query = { tag: tags, q: text || undefined, status: values(status), limit: PAGE };
        for await (const page of pages((cursor) => this.api.listHosts(project, { ...query, cursor }))) yield* page.hosts ?? [];
    }

    /** The host with this alias, hostname or ID. */
    async host(name: string): Promise<Host> {
        const found: Host[] = [];
        if (name.trim()) {
            for await (const h of this.#listHosts({ text: name })) {
                if (h.id === name || h.agent_id === name) return new Host(this, h);
                if (h.hostname === name || h.primary_alias === name) found.push(new Host(this, h));
            }
        }
        const [host, another] = found;
        if (!host) throw notFound(`no host has the name ${JSON.stringify(name)}`);
        if (another) throw new Ambiguous(`several hosts have the name ${JSON.stringify(name)}; use the ID of one: ${found.map((h) => h.id).join(", ")}`);
        return host;
    }

    /**
     * A command that installs the agent on a new host: for sh on linux and darwin,
     * for PowerShell on windows. It works once and for a limited time, and it is a
     * secret. Someone has to approve the host then.
     *
     * With skipTlsVerify the new host does not check the server's certificate. A
     * server with its own certificate authority needs that, unless the host trusts
     * the authority. Whoever is in between can then give the host another program:
     * only for a network that you trust.
     */
    async installCommand(os: "linux" | "darwin" | "windows", { skipTlsVerify = false } = {}): Promise<string> {
        const tool = new Map([["linux", "curl"], ["darwin", "curl"], ["windows", "powershell"]]).get(os);
        if (!tool) throw new PlatypusError(`no agent for ${JSON.stringify(os)}: want linux, darwin or windows`);
        const project = await this.projectId();
        const server_endpoint = (await this.api.getServerInfo()).public_addr || hostAndPort(this.#address);
        const link = await this.api.issueInstallArtifact(project, { server_endpoint, target_os: os });
        const command = (skipTlsVerify ? link.install_commands : link.install_commands_strict)?.[tool];
        if (!command) throw new PlatypusError(`the server gave no command for ${tool}`);
        return command;
    }

    /**
     * Starts a program on every host that matches, and does not wait:
     * task.results() does. Every host must be asked for with { all: true }.
     *
     * Hosts that wait for approval or were rejected are left out: compare with
     * hosts() to see which. More than 500 hosts are an error, and none gets the
     * command.
     */
    async exec(filter: FilterForMany, command: string, ...args: string[]): Promise<Task> {
        checkForMany(filter);
        const agent_ids: string[] = [];
        for await (const h of this.#listHosts(filter)) {
            if (h.agent_id && h.approval_status === "approved") agent_ids.push(h.agent_id);
        }
        if (agent_ids.length === 0) throw notFound(`no host matches ${describe(filter)}`);
        const started = await this.api.bulkExec(await this.projectId(), {
            agent_ids, command, args, async: true, timeout_ms: EXEC_TIMEOUT_MS, selector: describe(filter),
        });
        if (!("id" in started)) throw notPlatypus("no task");
        return new Task(this, started);
    }

    /** A task from before. */
    async task(id: string): Promise<Task> {
        return new Task(this, await this.api.bulkTaskGet(await this.projectId(), id));
    }

    /** The tasks of the project, the newest first. */
    async *tasks(): AsyncGenerator<Task> {
        const project = await this.projectId();
        for await (const page of pages((cursor) => this.api.bulkTaskList(project, { limit: PAGE, cursor }))) {
            for (const task of page.tasks ?? []) yield new Task(this, task);
        }
    }

    /** The alerts that match, the last seen first. */
    async *alerts({ state, severity, host }: AlertFilter = {}): AsyncGenerator<Alert> {
        const query = { state: state || undefined, severity: severity || undefined, host_id: await this.#hostId(host), limit: PAGE };
        const project = await this.projectId();
        for await (const page of pages((cursor) => this.api.listAlerts(project, { ...query, cursor }))) {
            for (const alert of page.alerts ?? []) yield newAlert(alert);
        }
    }

    /** Marks open alerts as seen. Without any it does nothing. */
    async acknowledge(...alerts: Pick<Alert, "id">[]): Promise<void> {
        for (let i = 0; i < alerts.length; i += PAGE) {
            await this.api.acknowledgeAlerts(await this.projectId(), { ids: alerts.slice(i, i + PAGE).map((a) => a.id) });
        }
    }

    /** What is broken on the hosts and nobody marked as expected, the worst first. */
    async *problems({ kind, severity, host, tag }: ProblemFilter = {}): AsyncGenerator<Problem> {
        if (tag) check({ tags: [tag] });
        const query = { host_id: await this.#hostId(host), kind: values(kind), severity: values(severity), tag: tag || undefined, limit: PAGE };
        const project = await this.projectId();
        for await (const page of pages((cursor) => this.api.listProblems(project, { ...query, cursor }))) {
            for (const problem of page.problems ?? []) yield newProblem(problem);
        }
    }

    async #hostId(name: string | undefined): Promise<string | undefined> {
        return name ? (await this.host(name)).id : undefined;
    }
}

function fromEnvironment(): ClientOptions {
    const { PLATYPUS_SERVER: address, PLATYPUS_TOKEN: token, PLATYPUS_PROJECT: project, PLATYPUS_CA: ca } = process.env;
    return { address, token, project, ca: ca ? readFileSync(ca, "utf8") : undefined };
}

/** Node takes the public authorities if there is none in ca, and says nothing. */
function checkCertificate(ca: string): void {
    try {
        new X509Certificate(ca);
    } catch (e) {
        throw new PlatypusError("the certificate authority (ca, or the file PLATYPUS_CA) has no certificate in the format PEM", { cause: e });
    }
}

/** The options that are given: undefined does not hide the environment. */
const set = (o: ClientOptions): ClientOptions => Object.fromEntries(Object.entries(o).filter(([, value]) => value !== undefined));

function pickProject(all: t.ProjectResponse[], name: string): string {
    const found = all.filter((p) => !name || p.id === name || p.name === name || p.slug === name);
    const [project, another] = found;
    if (!project) throw notFound(name ? `no project has the name ${JSON.stringify(name)}` : "the token sees no project");
    if (!another) return project.id;
    const names = found.map((p) => `${p.name} (${p.id})`).join(", ");
    throw new Ambiguous(name ? `several projects have the name ${JSON.stringify(name)}; use the ID of one: ${names}` : `there are several projects; name one: ${names}`);
}

const hostAndPort = (url: URL) => `${url.hostname}:${url.port || (url.protocol === "https:" ? 443 : 80)}`;
