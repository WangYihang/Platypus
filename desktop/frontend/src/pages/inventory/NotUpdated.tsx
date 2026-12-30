import { useQuery } from "@tanstack/react-query";

import HostLink from "@/components/HostLink";
import { locale, useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { listStoppedInventory } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";
import { qk } from "@/lib/queryKeys";

const NAMED = 5;

/** Of which look-only hosts the data of these kinds is no longer updated, and from when it is (#710). */
export default function NotUpdated({ kinds }: { kinds: readonly InventoryKind[] }) {
    const t = useT();
    const project = useCurrentProject();
    const { data: hosts = [] } = useQuery({
        queryKey: qk.stoppedInventory(project.id, kinds),
        queryFn: () => listStoppedInventory(project.id, kinds),
    });
    if (hosts.length === 0) return null;
    return (
        <p role="note" className="flex flex-wrap gap-x-3 gap-y-1 text-sm text-text-secondary">
            <span>{t("inventory:notUpdated.hosts", { count: hosts.length })}</span>
            {hosts.slice(0, NAMED).map((h) => (
                <span key={h.host_id}>
                    <HostLink project={project.slug} id={h.host_id} name={h.hostname} view="info" />{" "}
                    {t("inventory:notUpdated.from", { date: new Date(h.collected_at_unix * 1000).toLocaleDateString(locale()) })}
                </span>
            ))}
            {hosts.length > NAMED && <span>{t("inventory:moreHosts", { n: hosts.length - NAMED })}</span>}
        </p>
    );
}
