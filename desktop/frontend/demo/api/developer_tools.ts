import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { packagesOf } from "../world/packages";
import { repositoriesOf } from "../world/git";
import { uidOf } from "../world/accounts";
import { type Audit, auditRoutes } from "./audits";

/** The tools that are looked for, by the package that brings them. */
const PACKAGED: Record<string, [tool: string, path: string]> = {
    "python3": ["python", "/usr/bin/python3"], "perl-base": ["perl", "/usr/bin/perl"], "perl-interpreter": ["perl", "/usr/bin/perl"], git: ["git", "/usr/bin/git"], "docker.io": ["docker", "/usr/bin/docker"], gcc: ["gcc", "/usr/bin/gcc"], make: ["make", "/usr/bin/make"], "golang-go": ["go", "/usr/bin/go"],
};
/** The version of the tool in that of its package. */
const plain = (version: string) => /^(?:\d+:)?([\d.]+)/.exec(version)![1]!;

function toolsOf(h: Host): (api.Tool & { flags?: undefined })[] {
    const packaged = packagesOf(h).filter((p) => PACKAGED[p.name]).map((p) => {
        const [tool, path] = PACKAGED[p.name]!;
        return { tool, version: plain(p.version), path, source: "package", package: p.name, package_version: p.version, arch: p.arch, user: "", default: true };
    });
    const nvm = "/home/deploy/.nvm/versions/node";
    const versions = h.files.find(nvm) ? [...h.files.dir(nvm).entries.keys()] : [];
    const node = versions.map((v) => ({ tool: "node", version: v.slice(1), path: `${nvm}/${v}`, source: "nvm", user: "deploy", default: v.startsWith("v22") }));
    return [...packaged, ...node].sort((a, b) => (a.tool < b.tool ? -1 : 1));
}

const developerTools: Audit<api.Tool & { flags?: api.AuditFlag[] }> = { name: "developer_tools", path: "developer-tools", list: "items", items: toolsOf, type: (t) => t.tool, evidence: (t) => t.path };

export const gitRepositories: Audit<api.GitreposRepository> = {
    name: "git_repositories", path: "git-repositories", list: "items", type: (r) => r.type, evidence: (r) => `${r.path}, remote origin`,
    items: (h) =>
        repositoriesOf(h).map((r) => ({
            type: "normal", path: r.path, branch: r.branch, commit: r.commit, owner: r.owner, uid: uidOf(r.owner), user: /^\/home\/(\w+)/.exec(r.path)?.[1] ?? "", mode: r.mode, changed_unix: r.changed, fetched_unix: r.fetched, upstream: r.upstream, in_sync: r.inSync, remotes: r.remotes, traits: [],
            flags: r.remotes.some((x) => x.credential) ? [{ flag: "credential_in_config", severity: "high" }] : [],
        })),
};

export const developerRoutes = { ...auditRoutes(developerTools), ...auditRoutes(gitRepositories) };
