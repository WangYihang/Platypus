import { useMemo } from "react";
import { ArrowDownUp } from "lucide-react";

import DataTable from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { useCurrentProject } from "@/layout/ProjectShell";
import { useHostFilter } from "@/lib/queries/hosts";
import type { TransferItem } from "@/lib/transfers";
import { useKnownHere } from "@/lib/useMoving";
import { useTableState } from "@/lib/useTableState";

import TransferDetail from "./transfers/TransferDetail";
import { TRANSFER_FILTERS, transferColumns } from "./transfers/transferColumns";
import { useTransferPages } from "./transfers/useTransferPages";
import { useT } from "@/i18n";

// TransfersPage is every file moved to or from the project's hosts: the
// record, where the transfers drawer shows what is moving now.
export default function TransfersPage() {
    const t = useT();
    const project = useCurrentProject();
    const state = useTableState(TRANSFER_FILTERS);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const columns = useMemo(() => transferColumns(t, host), [t, host]);
    const query = useMemo(
        () => ({
            q: q.trim(),
            status: filters.status[0],
            direction: filters.direction[0],
            host_id: filters.host_id[0],
        }),
        [q, filters],
    );
    const listed = useTransferPages(project.id, query);
    const items = useKnownHere(listed.items);
    const page = { ...listed, items } as typeof listed;
    return (
        <PageBody>
            <DataTable<TransferItem>
                key={project.id}
                mode="server"
                id="transfers"
                noun="transfer"
                state={state}
                columns={columns}
                page={page}
                rowID={(it) => it.id}
                detail={(it) => <TransferDetail it={it} />}
                search={t("transfers:search")}
                empty={
                    <StateView
                        state="empty"
                        icon={<ArrowDownUp />}
                        title={t("transfers:empty.title")}
                        description={t("transfers:empty.description")}
                    />
                }
            />
        </PageBody>
    );
}
