// The developer tools (#452) and Git repositories (#448) of the fake host.

const HOUR = 3600;
const DAY = 24 * HOUR;
const now = () => Math.floor(Date.now() / 1000);

type Row = Record<string, unknown> & { path: string; user: string; flags?: { flag: string; severity: string }[] };

const head = (types: Record<string, number>, users: string[], over: object = {}) => ({
    host_id: "host-web",
    collected: true,
    collected_at_unix: now() - 2 * HOUR,
    incomplete: false,
    items_total: Object.values(types).reduce((a, b) => a + b, 0),
    types,
    users,
    counts: {},
    warnings: [],
    policy_mode: "full",
    findings: [],
    ...over,
});

export const developerTools = () => head({ python: 3, node: 2, go: 1, docker: 1, kubectl: 1, git: 1 }, ["ada", "deploy"]);

const tool = (name: string, version: string, path: string, source: string, over: object = {}): Row => ({
    tool: name, version, path, source, user: "", default: true, ...over,
});

const tools = (): Row[] => [
    tool("python", "3.12.3", "/usr/bin/python3.12", "package", { package: "python3.12-minimal", package_version: "3.12.3-1ubuntu0.9", arch: "amd64" }),
    tool("go", "1.27.5", "/usr/local/go", "directory"),
    tool("git", "2.43.0", "/usr/bin/git", "package", { package: "git", package_version: "1:2.43.0-1ubuntu7.3", arch: "amd64" }),
    tool("docker", "29.1.0", "/usr/bin/docker", "package", { package: "docker-ce-cli", package_version: "5:29.1.0-1~ubuntu.24.04~noble", arch: "amd64" }),
    tool("kubectl", "", "/usr/local/bin/kubectl", "program"),
    tool("python", "3.13.1", "/home/ada/.pyenv/versions/3.13.1", "pyenv", { user: "ada" }),
    tool("python", "3.11.9", "/home/ada/.pyenv/versions/3.11.9", "pyenv", { user: "ada", default: false }),
    tool("node", "22.12.0", "/home/deploy/.nvm/versions/node/v22.12.0", "nvm", { user: "deploy" }),
    tool("node", "18.20.4", "/home/deploy/.nvm/versions/node/v18.20.4", "nvm", { user: "deploy", default: false }),
];

export function gitRepositories() {
    const finding = (flag: string, severity: string, confidence: string, title: string, evidence: string, remediation: string) => ({
        check_id: `git_repositories.${flag}`, severity, confidence, title, description: "", evidence, remediation,
    });
    return head({ normal: 3, bare: 1, worktree: 1 }, ["ada", "deploy"], {
        warnings: [{ code: "not_searched", path: "/var/lib/jenkins", message: "the home of jenkins was not searched" }],
        findings: [
            finding("credential_in_config", "high", "high", "The configuration of a repository holds a credential", "/home/deploy/shop, remote origin", "Revoke the credential and take it out: `git remote set-url` with an address without it."),
            finding("in_web_root", "medium", "medium", "A repository is where a web server reads", "/var/www/shop", "Ask the web server for /.git/HEAD. Have it refuse /.git, or deploy the files without the repository."),
        ],
    });
}

const repo = (path: string, over: object = {}): Row => ({
    type: "normal", path, user: "", owner: "root", uid: 0, mode: 0o755, branch: "main", commit: "9f3c1a7be2d84f60915ac7d3e8b2046f1d5a7c39",
    remotes: [], traits: [], flags: [], changed_unix: now() - 4 * DAY, ...over,
});
const origin = (url: string, credential = false) => ({ name: "origin", url, credential });

const repositories = (): Row[] => [
    repo("/home/ada/platform", {
        user: "ada", owner: "ada", uid: 1000, branch: "feature/quotas", upstream: "origin/feature/quotas", in_sync: false, state: "rebase",
        remotes: [origin("git@git.example.com:team/platform.git"), { name: "fork", url: "https://git.example.com/ada/platform.git", credential: false }],
        traits: ["hooks", "submodules"], changed_unix: now() - 40 * 60, fetched_unix: now() - 5 * HOUR,
    }),
    repo("/home/ada/platform-fix", { type: "worktree", main: "/home/ada/platform", user: "ada", owner: "ada", uid: 1000, branch: "fix/login", changed_unix: now() - 9 * DAY }),
    repo("/home/deploy/shop", {
        user: "deploy", owner: "deploy", uid: 1001, upstream: "origin/main", in_sync: true, fetched_unix: now() - DAY,
        remotes: [origin("https://git.example.com/shop/web.git", true)], flags: [{ flag: "credential_in_config", severity: "high" }],
    }),
    repo("/srv/git/shop.git", { type: "bare", owner: "git", uid: 998, changed_unix: undefined }),
    repo("/var/www/shop", {
        owner: "www-data", uid: 33, branch: "", remotes: [origin("https://git.example.com/shop/web.git")],
        flags: [{ flag: "in_web_root", severity: "medium" }],
    }),
];

function pick(rows: Row[], type: (r: Row) => unknown, params: URLSearchParams) {
    const [types, q, user, flag] = [params.getAll("type"), params.get("q") ?? "", params.get("user"), params.get("flag")];
    const items = rows.filter((r) =>
        (!types.length || types.includes(String(type(r)))) && JSON.stringify(r).includes(q) && (!user || r.user === user) &&
        (!flag || !!r.flags?.some((f) => f.flag === flag)) && (!params.has("flagged") || !!r.flags?.length));
    return { items, total: items.length };
}

export const toolList = (params: URLSearchParams) => pick(tools(), (r) => r.tool, params);
export const repositoryList = (params: URLSearchParams) => pick(repositories(), (r) => r.type, params);
