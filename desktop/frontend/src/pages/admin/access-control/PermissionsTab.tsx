import { useQuery } from "@tanstack/react-query";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import StateView from "@/components/StateView";
import { type RBACPermission, listRBACPermissions } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

const COLUMNS: readonly CompleteColumn<RBACPermission>[] = [
    field("slug", "Permission", { primary: true, mono: true }),
    field("resource", "Resource", { filter: true, phone: "beside" }),
    field("description", "Description", { phone: "below", className: "whitespace-normal" }),
];

const FILTERS = ["resource"] as const;
const BY_NAME = { id: "slug", desc: false };

export default function PermissionsTab() {
    const { data, error, refetch } = useQuery({
        queryKey: qk.adminPermissions(),
        queryFn: () => listRBACPermissions(),
    });
    const state = useTableState(FILTERS, BY_NAME);
    return (
        <DataTable<RBACPermission>
            mode="complete"
            id="permissions"
            noun="permission"
            state={state}
            columns={COLUMNS}
            rows={data}
            error={error}
            refetch={refetch}
            rowID={(p) => p.slug}
            search="Search permissions"
            empty={<StateView state="empty" title="No permissions" />}
        />
    );
}
