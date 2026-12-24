import type { ComponentProps, ReactNode } from "react";

import Section from "@/components/Section";
import StateView from "@/components/StateView";
import type { AuditFilter, AuditPage, HostAudit } from "@/lib/api";

import AuditTable from "./AuditTable";
import { flagQuery } from "./flags";

// showIn filters the table of id and scrolls to it.
export const showIn = (id: string, filter: () => void) => {
    filter();
    document.getElementById(id)?.scrollIntoView({ block: "start" });
};

type Props<R extends object> = Omit<ComponentProps<typeof AuditTable<R>>, "audit" | "list" | "filter" | "empty"> & {
    audit: HostAudit;
    api: { list: (pid: string, hid: string, filter: AuditFilter, cursor?: string) => Promise<AuditPage<object>> };
    type: string;
    id: string;
    title: string;
    /** A remark, or a control too. */
    aside: ReactNode;
    /** Says that there are none. */
    none: string;
    flags?: readonly string[];
};

// ItemSection is a section with the items of one type of a stored inventory.
export default function ItemSection<R extends object>({ audit, api, type, title, aside, none, flags = [], ...table }: Props<R>) {
    return (
        <div id={table.id}>
            <Section title={title} aside={aside}>
                <AuditTable<R>
                    {...table}
                    audit={{ items_total: audit.types[type] ?? 0 }}
                    // The server returns items of this type only.
                    list={api.list as ComponentProps<typeof AuditTable<R>>["list"]}
                    filter={{ type: [type], ...flagQuery(flags) }}
                    empty={<StateView state="empty" title={none} />}
                />
            </Section>
        </div>
    );
}
