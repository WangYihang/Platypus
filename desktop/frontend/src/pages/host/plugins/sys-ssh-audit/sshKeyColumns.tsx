import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { Badge } from "@/components/ui/badge";
import type { SSHKey } from "@/lib/api";

import HiddenValue from "../shared/HiddenValue";
import { type T, t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

export const keyType = (type: string, bits?: number | null) => (bits ? t("collected:ssh.keyType", { type, bits }) : type);

export const sshKeyID = (k: SSHKey) => `${k.host_id}:${k.user}:${k.path}:${k.line}`;

const secondary = "text-text-secondary";

// sshKeyColumns show the keys that log in to a host, and with a search
// over hosts its own keys too.
export const sshKeyColumns = (t: T): ServerColumn<SSHKey>[] => [
    {
        id: "user",
        header: t("collected:facts.user"),
        primary: true,
        cell: (k) =>
            k.kind === "host" ? <span className={secondary}>{t("collected:ssh.hostItself")}</span> : <Mono>{k.user}</Mono>,
    },
    {
        id: "key",
        header: t("collected:ssh.key"),
        phone: "below",
        cell: (k) => (
            <div title={k.line ? t("collected:facts.atLine", { path: k.path, line: k.line }) : k.path}>
                <div>{keyType(k.key_type, k.bits)}</div>
                <div className="font-mono text-xs wrap-anywhere text-text-muted">{k.fingerprint}</div>
            </div>
        ),
    },
    { id: "comment", header: t("collected:ssh.comment"), phone: "left", className: secondary, cell: (k) => k.comment || t("collected:facts.none") },
    {
        id: "options",
        header: t("collected:ssh.options"),
        className: "min-w-40 text-xs whitespace-normal text-text-secondary",
        cell: (k) => <Options options={k.options ?? []} />,
    },
    {
        id: "last_login",
        header: t("collected:ssh.lastLogin"),
        phone: "right",
        className: secondary,
        cell: (k) => (k.kind === "host" ? t("collected:ssh.doesNotLogIn") : <LastLogin use={k.last_login} />),
    },
];

function Options({ options }: { options: NonNullable<SSHKey["options"]> }) {
    const t = useT();
    if (options.length === 0) return t("collected:facts.none");
    return (
        <ul className="grid gap-1">
            {options.map((o, i) => (
                <li key={`${o.name}-${i}`} className="flex flex-wrap items-center gap-1">
                    <span className="font-mono">{o.value === undefined ? o.name : `${o.name}=`}</span>
                    {o.value !== undefined && <HiddenValue value={o.value} />}
                    {!o.known && <Badge tone="warning">{t("collected:ssh.unknownOption")}</Badge>}
                </li>
            ))}
        </ul>
    );
}

function LastLogin({ use }: { use: SSHKey["last_login"] }) {
    const t = useT();
    if (!use) return <Badge title={t("collected:ssh.useHiddenWhy")}>{t("collected:ssh.useHidden")}</Badge>;
    const at = (us: number) => <Ago at={new Date(us / 1000)} />;
    if (use.host_us) return at(use.host_us);
    if (use.project_us) return <Trans k="collected:ssh.onAnotherHost" parts={{ ago: at(use.project_us) }} />;
    return <span title={t("collected:ssh.notSeenWhy")}>{t("collected:ssh.notSeen")}</span>;
}
