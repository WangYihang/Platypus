import type * as api from "@/lib/api/schema.gen";

import { logins as accountsOfPeople } from "../world/accounts";
import { textOf } from "../world/files";
import type { Host } from "../world/host";
import { world } from "../world/current";
import { hex } from "../world/random";
import { hostsIn } from "../world/world";
import { collected } from "./audits";
import { type Found, countSeverities, finding } from "./findings";
import { logins } from "./logins";
import { chosenHosts, has, lets, page } from "./pages";
import { HOST, P, type Routes, hostOf } from "./server";

const CONFIG = "/etc/ssh/sshd_config";
/** What sshd does without a word about it. */
export const USUAL_SSH: Record<string, string> = { port: "22", permitrootlogin: "prohibit-password", passwordauthentication: "yes", pubkeyauthentication: "yes", x11forwarding: "no", maxauthtries: "6", permitemptypasswords: "no" };
const VERSIONS: Record<string, string> = { ubuntu: "OpenSSH_9.6p1", debian: "OpenSSH_9.2p1", rocky: "OpenSSH_9.9p1" };

const read = (h: Host, path: string) => {
    const node = h.files.find(path);
    return node?.kind === "file" ? textOf(node) : "";
};

/** The settings of the file as it is now: an edit in the terminal counts. */
function settings(h: Host): api.SshauditSetting[] {
    const all = read(h, CONFIG).split("\n").map((text, i) => ({ line: i + 1, words: text.trim().split(/\s+/) })).filter(({ words: [key = ""] }) => key && !key.startsWith("#"));
    const seen = new Set<string>();
    return all.map(({ line, words: [key = "", ...value] }) => {
        const keyword = key.toLowerCase();
        const shadowed = seen.has(keyword);
        seen.add(keyword);
        return { file: CONFIG, line, keyword, value: value.join(" "), match: null, shadowed };
    });
}

export function sshSetting(h: Host, keyword: string): string {
    return settings(h).find((s) => s.keyword === keyword)?.value ?? USUAL_SSH[keyword] ?? "";
}

export function sshFindings(h: Host): Found[] {
    const found: Found[] = [];
    if (sshSetting(h, "passwordauthentication") === "yes") found.push({ id: "ssh_audit.password_authentication", severity: "medium", evidence: "PasswordAuthentication yes" });
    if (sshSetting(h, "permitrootlogin") === "yes") found.push({ id: "ssh_audit.root_login", severity: "medium", evidence: "PermitRootLogin yes" });
    if (sshSetting(h, "permitemptypasswords") === "yes") found.push({ id: "ssh_audit.permit_empty_passwords", severity: "critical", evidence: "PermitEmptyPasswords yes" });
    return found;
}

const print = (text: string) => `SHA256:${btoa(hex(text, 64).replace(/../g, (h) => String.fromCharCode(parseInt(h, 16)))).slice(0, 43)}`;

/** The keys that open an account; those of people are the ones they come with. */
function keysOf(h: Host): api.SSHKeyView[] {
    const authorized = ["root", ...accountsOfPeople()].flatMap((user) => {
        const path = `${user === "root" ? "/root" : `/home/${user}`}/.ssh/authorized_keys`;
        return read(h, path).split("\n").flatMap((text, i): api.SSHKeyView[] => {
            const [, key_type, body, comment] = /(ssh-\w+|ecdsa-\S+)\s+(\S+)\s*(.*)$/.exec(text) ?? [];
            if (!key_type || !body) return [];
            const fingerprint = world.people.find((p) => p.account && comment?.startsWith(`${p.name}@`))?.key ?? print(body);
            const last = (hosts: Host[]) => hosts.flatMap(logins).filter((l) => l.kind === "login" && l.key_fingerprint === fingerprint && l.user === user).reduce((most, l) => Math.max(most, l.ts_us), 0) || undefined;
            return [{
                host_id: h.id, hostname: h.facts.name, kind: "authorized", user, path, line: i + 1, key_type, bits: key_type === "ssh-rsa" ? 3072 : 256, fingerprint, comment, options: [], last_login: { host_us: last([h]), project_us: last(hostsIn(h.project.id)) },
            }];
        });
    });
    return [...authorized, { host_id: h.id, hostname: h.facts.name, kind: "host", path: "/etc/ssh/ssh_host_ed25519_key.pub", key_type: "ssh-ed25519", bits: 256, fingerprint: print(`${h.id} host key`) }];
}

function accounts(h: Host): api.Account[] {
    return read(h, "/etc/passwd").split("\n").map((line) => line.split(":")).filter(([, , , , , , shell = ""]) => shell.endsWith("sh")).map(([user = "", , uid, gid, , home = "", shell = ""]) => {
        const ssh = h.files.find(`${home}/.ssh`);
        const dir = h.files.find(home);
        const id = Number(uid);
        return {
            user, uid: id, gid: Number(gid), home, shell, login_shell: true, source: "passwd", authorized_keys: keysOf(h).filter((k) => k.user === user).length,
            home_dir: dir ? { status: "ok", mode: dir.mode, uid: id, gid: id } : { status: "missing", mode: 0 }, ssh_dir: ssh ? { status: "ok", mode: ssh.mode, uid: id, gid: id } : { status: "missing", mode: 0 },
        };
    });
}

async function audit(h: Host): Promise<api.HostSSHAudit> {
    const all = accounts(h);
    const keys = keysOf(h);
    const own = settings(h);
    const effective = Object.keys({ ...USUAL_SSH, ...Object.fromEntries(own.map((s) => [s.keyword, ""])) }).map((keyword): api.EffectiveSetting => ({ keyword, value: sshSetting(h, keyword), origin: "sshd" }));
    const mode = (path: string): api.SshauditFile => ({ path, mode: h.files.find(path)?.mode ?? 0o600, uid: 0, gid: 0 });
    return {
        ...collected(h), project_id: h.project.id, policy_mode: "full", redaction: "none", users_total: all.length, accounts: all, authorized_keys: keys.filter((k) => k.kind === "authorized").length, warnings: [], findings: await Promise.all(sshFindings(h).map(finding)),
        config: {
            sshd: { config_present: true, installed: true, path: "/usr/sbin/sshd", version: VERSIONS[h.facts.system.platform] ?? null }, effective: { source: "sshd", settings: effective }, effective_root: { source: "sshd", settings: [] },
            settings: own, files: [mode(CONFIG)], match_blocks: [], external_key_sources: [], private_host_keys: [mode("/etc/ssh/ssh_host_ed25519_key")], truncated: false, warnings: [],
            host_keys: keys.filter((k) => k.kind === "host").map((k) => ({ path: k.path, type: k.key_type, bits: k.bits ?? null, fingerprint: k.fingerprint })),
        },
    };
}

export const sshRoutes: Routes = {
    [`GET ${HOST}/ssh-audit`]: (c) => audit(hostOf(c)),
    [`GET ${HOST}/ssh-keys`]: (c): api.HostSSHKeys => ({ ...collected(hostOf(c)), redaction: "none", keys: keysOf(hostOf(c)).filter((k) => lets(c.query, "kind", k.kind)) }),
    [`POST ${HOST}/ssh-audit/refresh`]: (c): api.SSHAuditRefreshed => {
        const h = hostOf(c);
        const keys = keysOf(h);
        const authorized = keys.filter((k) => k.kind === "authorized").length;
        return { ...collected(h), accounts: accounts(h).length, authorized_keys: authorized, host_keys: keys.length - authorized, findings: countSeverities(sshFindings(h)) };
    },
    [`GET ${P}/inventory/ssh-keys/search`]: ({ at, query }): api.SSHKeySearchResult => {
        const found = chosenHosts({ at, query }).flatMap(keysOf).filter((k) => has(query, k.comment, k.fingerprint, k.user) && lets(query, "kind", k.kind) && lets(query, "user", k.user) && lets(query, "fingerprint", k.fingerprint) && lets(query, "key_type", k.key_type));
        const { items, next_cursor } = page(found, query);
        return { keys: items, next_cursor, redaction: "none" };
    },
};

