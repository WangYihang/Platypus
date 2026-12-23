import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import StateView from "@/components/StateView";
import { type RBACPermission, listRBACPermissions } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";
import { type T, translated, useT } from "@/i18n";

const permissionColumns = (t: T): readonly CompleteColumn<RBACPermission>[] => [
    field("slug", t("admin:access.permission"), { primary: true, mono: true }),
    field("resource", t("admin:access.resource"), { filter: true, phone: "beside" }),
    field("description", t("common:labels.description"), {
        phone: "below",
        className: "whitespace-normal",
        text: (p) => translated("common:permissions", p.slug, p.description),
    }),
];

const FILTERS = ["resource"] as const;
const BY_NAME = { id: "slug", desc: false };

export default function PermissionsTab() {
    const t = useT();
    const columns = useMemo(() => permissionColumns(t), [t]);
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
            columns={columns}
            rows={data}
            error={error}
            refetch={refetch}
            rowID={(p) => p.slug}
            search={t("admin:access.searchPermissions")}
            empty={<StateView state="empty" title={t("admin:access.noPermissions")} />}
        />
    );
}
