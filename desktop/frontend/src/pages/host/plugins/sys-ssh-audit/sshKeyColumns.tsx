import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { Badge } from "@/components/ui/badge";
import type { SSHKey } from "@/lib/api";
import { fromNow } from "@/lib/time";

import HiddenValue from "../shared/HiddenValue";

export const COMMAND_HIDDEN = "This may hold a secret. Seeing it needs inventory:secrets";

export const keyType = (type: string, bits?: number | null) => (bits ? `${type}, ${bits} bits` : type);

export const sshKeyID = (k: SSHKey) => `${k.host_id}:${k.user}:${k.path}:${k.line}`;

const secondary = "text-text-secondary";

// SSH_KEY_COLUMNS show the keys that log in to a host, and with a search
// over hosts its own keys too.
export const SSH_KEY_COLUMNS: ServerColumn<SSHKey>[] = [
    {
        id: "user",
        header: "User",
        primary: true,
        cell: (k) =>
            k.kind === "host" ? <span className={secondary}>The host itself</span> : <Mono>{k.user}</Mono>,
    },
    {
        id: "key",
        header: "Key",
        phone: "below",
        cell: (k) => (
            <div title={k.line ? `${k.path}, line ${k.line}` : k.path}>
                <div>{keyType(k.key_type, k.bits)}</div>
                <div className="font-mono text-xs wrap-anywhere text-text-muted">{k.fingerprint}</div>
            </div>
        ),
    },
    { id: "comment", header: "Comment", phone: "left", className: secondary, cell: (k) => k.comment || "None" },
    {
        id: "options",
        header: "Options",
        className: "min-w-40 text-xs whitespace-normal text-text-secondary",
        cell: (k) => <Options options={k.options ?? []} />,
    },
    {
        id: "last_login",
        header: "Last login",
        phone: "right",
        className: secondary,
        cell: (k) => (k.kind === "host" ? "Does not log in" : <LastLogin use={k.last_login} />),
    },
];

function Options({ options }: { options: NonNullable<SSHKey["options"]> }) {
    if (options.length === 0) return "None";
    return (
        <ul className="grid gap-1">
            {options.map((o, i) => (
                <li key={`${o.name}-${i}`} className="flex flex-wrap items-center gap-1">
                    <span className="font-mono">{o.value === undefined ? o.name : `${o.name}=`}</span>
                    {o.value !== undefined && <HiddenValue value={o.value} why={COMMAND_HIDDEN} />}
                    {!o.known && <Badge tone="warning">unknown to sshd</Badge>}
                </li>
            ))}
        </ul>
    );
}

function LastLogin({ use }: { use: SSHKey["last_login"] }) {
    if (!use) {
        return (
            <Badge title="When a key was used comes from the login timeline, which needs inventory:history">Hidden</Badge>
        );
    }
    const at = (us: number) => fromNow(new Date(us / 1000));
    if (use.host_us) return at(use.host_us);
    if (use.project_us) return `${at(use.project_us)}, on another host`;
    return <span title="No stored login used this key. See on Logins since when they are complete.">Not seen</span>;
}
