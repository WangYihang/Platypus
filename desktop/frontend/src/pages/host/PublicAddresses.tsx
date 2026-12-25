import RemoteAddr from "@/components/RemoteAddr";
import { useT } from "@/i18n";
import type { Host, HostSysInfo } from "@/lib/api";

type Found = { ip?: string; source?: string; by?: string };

// foundAddresses are the public addresses of one family with how each was
// found: as the agent says now, else as the server stored them. An agent from
// before v2.3 says none.
export function foundAddresses(host: Host, info: HostSysInfo | null, v6: boolean): Found[] {
    const all: Found[] = info?.public_addresses?.length ? info.public_addresses : host.public_addresses ?? [];
    return all.filter((a) => a.ip && a.ip.includes(":") === v6);
}

// PublicAddresses shows them, each with its source.
export default function PublicAddresses({ host, found }: { host: Host; found: Found[] }) {
    const t = useT();
    const how = ({ source, by = "" }: Found) => {
        if (source === "link") return t("host:info.foundBy.link");
        if (source === "website") return t("host:info.foundBy.website", { by });
        return by ? t("host:info.foundBy.stun", { by }) : t("host:info.foundBy.server");
    };
    return (
        <div className="flex flex-col gap-2">
            {found.map((a) => {
                const known = host.public_addresses?.find((h) => h.ip === a.ip)?.info;
                return (
                    <div key={a.ip} className="flex min-w-0 flex-col gap-0.5">
                        <RemoteAddr addr={a.ip!} info={known} fetchInfo={!known} />
                        <span className="text-xs text-text-secondary">{how(a)}</span>
                    </div>
                );
            })}
            {found.length > 1 && <p className="text-xs text-text-secondary">{t("host:info.foundBy.several")}</p>}
        </div>
    );
}
