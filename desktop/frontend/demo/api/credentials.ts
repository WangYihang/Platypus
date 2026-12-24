import type * as api from "@/lib/api/schema.gen";

import { UIDS } from "../world/accounts";
import { type File, parentOf } from "../world/files";
import type { Host } from "../world/host";
import { type Audit, auditRoutes } from "./audits";
import { type Routes } from "./server";

const KINDS: [pattern: RegExp, kind: string][] = [
    [/\/\.env$/, "env_file"], [/\/ssl\/.*\.key$|\/haproxy\/certs\/.*\.pem$/, "tls_key"], [/\/\.git-credentials$/, "git"], [/\/\.pgpass$/, "database"], [/\/\.docker\/config\.json$/, "registry"], [/\/\.aws\/credentials$/, "cloud"],
];

/** The flag of its mode, unless only one user gets into a directory above it. */
function flagsOf(mode: number, closed: string | undefined): api.AuditFlag[] {
    if (mode & 0o077 && closed) return [{ flag: "protected_by_directory_only", severity: "low" }];
    if (mode & 0o004) return [{ flag: "readable_by_everyone", severity: "high" }];
    return mode & 0o040 ? [{ flag: "readable_by_group", severity: "medium" }] : [];
}

function fileOf(h: Host, path: string, node: File, kind: string): api.CredentialfilesFile {
    let above = parentOf(path);
    while (above !== "/" && h.files.dir(above).mode & 0o055) above = parentOf(above);
    const closed_by = above === "/" ? undefined : above;
    const uid = UIDS[node.owner] ?? 0;
    return {
        path, kind, certain: kind !== "env_file", owner: node.owner, user: /^\/home\/(\w+)/.exec(path)?.[1] ?? (path.startsWith("/root/") ? "root" : ""), uid, gid: uid, mode: node.mode, mtime_unix: node.mtime, size: node.size,
        ...(closed_by && { closed_by }), flags: flagsOf(node.mode, closed_by),
    };
}

/** Read from the files of the host: chmod 600 ends a finding. */
const credentialFiles: Audit<api.CredentialfilesFile> = {
    name: "credential_files", path: "credential-files", list: "files", type: (f) => f.kind, evidence: (f) => `${f.path} (mode ${f.mode.toString(8).padStart(4, "0")})`,
    items: (h) =>
        ["/etc", "/home", "/root", "/srv"].flatMap((dir) => [...h.files.walk(dir)]).flatMap(([path, node]) => {
            const kind = KINDS.find(([pattern]) => pattern.test(path))?.[1];
            return kind && node.kind === "file" ? [fileOf(h, path, node, kind)] : [];
        }),
};

export { credentialFiles };
export const credentialRoutes: Routes = auditRoutes(credentialFiles);
