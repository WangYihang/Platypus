import { logins } from "./accounts";
import type { Host } from "./host";
import { plant, withMeta } from "./spec";
import { OPENED } from "./time";
import { failuresOn, routine } from "./visits";

/** Puts what people did before into the host: who was there, the log and the files of the shells. */
export function remember(host: Host) {
    host.visits = [...routine(host), ...(host.project.visits[host.facts.name]?.() ?? [])].filter((v) => v.at < (host.facts.offlineSince ?? OPENED)).sort((a, b) => a.at - b.at);
    host.failures = failuresOn(host);
    const ssh = host.sshd;
    for (const { via, who, port, at, end, password } of host.visits) {
        if (via !== "ssh") continue;
        host.log(ssh, `Accepted ${password ? "password" : "publickey"} for ${who.account} from ${who.ip} port ${port} ssh2${password ? "" : `: ED25519 ${who.key}`}`, 6, at);
        host.log(ssh, `pam_unix(sshd:session): session closed for user ${who.account}`, 6, end);
    }
    for (const { user, known, ip, port, at } of host.failures) host.log(ssh, `Failed password for ${known ? "" : "invalid user "}${user} from ${ip} port ${port} ssh2`, 6, at);
    host.journal.sort((a, b) => a.at - b.at);
    for (const account of ["root", ...logins()]) {
        const typed = host.typed(account);
        const home = account === "root" ? "/root" : `/home/${account}`;
        const text = typed.map((t) => `#${t.at}\n${t.command}\n`).join("");
        if (text) plant(host.files, `${home}/.bash_history`, withMeta({ owner: account, mode: 0o600, at: typed.at(-1)!.at }, text));
    }
}
