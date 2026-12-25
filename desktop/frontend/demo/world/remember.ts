import { logins } from "./accounts";
import type { Host } from "./host";
import { sshLog } from "./live";
import { plant, withMeta } from "./spec";
import { OPENED } from "./time";
import { failuresOn, routine } from "./visits";

/** Puts what people did before into the host: who was there, the log and the files of the shells. */
export function remember(host: Host) {
    host.visits = [...(host.linux ? routine(host) : []), ...(host.project.visits[host.facts.name]?.() ?? [])].filter((v) => v.at < (host.facts.offlineSince ?? OPENED)).sort((a, b) => a.at - b.at);
    host.failures = failuresOn(host);
    for (const l of sshLog(host)) host.log(l.unit, l.message, l.priority, l.at);
    host.journal.sort((a, b) => a.at - b.at);
    for (const account of [host.kind.user, ...(host.linux ? logins() : [])]) {
        const typed = host.typed(account);
        const text = typed.map((t) => `${host.linux ? `#${t.at}\n` : ""}${t.command}\n`).join("");
        if (text) plant(host.files, `${host.kind.home(account)}/${host.kind.history}`, withMeta({ owner: account, mode: 0o600, at: typed.at(-1)!.at }, text));
    }
}
