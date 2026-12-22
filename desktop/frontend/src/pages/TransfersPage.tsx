import { useMemo } from "react";
import { ArrowDownUp } from "lucide-react";
import { toast } from "sonner";

import DataTable from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { useCurrentProject } from "@/layout/ProjectShell";
import { humanizeError } from "@/lib/humanizeError";
import { useHostFilter } from "@/lib/queries/hosts";
import { type TransferItem, cancelTransfer } from "@/lib/transfers";
import { useTableState } from "@/lib/useTableState";

import TransferDetail from "./transfers/TransferDetail";
import { TRANSFER_FILTERS, transferColumns } from "./transfers/transferColumns";
import { useTransferPages } from "./transfers/useTransferPages";

const cancel = (it: TransferItem) =>
    void cancelTransfer({ projectId: it.project_id, transferId: it.id }).catch((e) =>
        toast.error(`Could not cancel: ${humanizeError(e)}`),
    );

// TransfersPage is every file moved to or from the project's hosts: the
// record, where the transfers drawer shows what is moving now.
export default function TransfersPage() {
    const project = useCurrentProject();
    const state = useTableState(TRANSFER_FILTERS);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const columns = useMemo(() => transferColumns(host, cancel), [host]);
    const query = useMemo(
        () => ({
            q: q.trim(),
            status: filters.status[0],
            direction: filters.direction[0],
            host_id: filters.host_id[0],
        }),
        [q, filters],
    );
    const page = useTransferPages(project.id, query);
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
                search="Search paths"
                refreshable
                empty={
                    <StateView
                        state="empty"
                        icon={<ArrowDownUp />}
                        title="No transfers yet"
                        description="Downloads and uploads from the file browser appear here."
                    />
                }
            />
        </PageBody>
    );
}
