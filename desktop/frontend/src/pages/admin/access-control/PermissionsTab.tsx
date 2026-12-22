import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import Card from "../../../components/Card";
import Mono from "../../../components/Mono";
import { font, palette } from "../../../layout/theme";
import { type RBACPermission, listRBACPermissions } from "../../../lib/api";
import { qk } from "../../../lib/queryKeys";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";

import StateView from "@/components/StateView";

export default function PermissionsTab() {
    const { data: rows = null, error, refetch } = useQuery({
        queryKey: qk.adminPermissions(),
        queryFn: () => listRBACPermissions(),
    });

    const grouped = useMemo(() => {
        if (!rows) return null;
        const m = new Map<string, RBACPermission[]>();
        for (const p of rows) {
            const list = m.get(p.resource) ?? [];
            list.push(p);
            m.set(p.resource, list);
        }
        return Array.from(m.entries()).sort((a, b) => a[0].localeCompare(b[0]));
    }, [rows]);

    if (rows === null) {
        return (
            <Card>
                <StateView state="loading" what="permissions" error={error} onRetry={refetch} />
            </Card>
        );
    }

    return (
        <div className="space-y-4">
            {grouped?.map(([resource, perms]) => (
                <Card key={resource} header={resource} flush>
                    <Table>
                        <TableBody>
                            {perms.map((p) => (
                                <TableRow key={p.slug}>
                                    <TableCell className="w-[220px]">
                                        <Mono>{p.slug}</Mono>
                                    </TableCell>
                                    <TableCell>
                                        <span style={{ color: palette.textSecondary, fontSize: font.size.sm }}>
                                            {p.description}
                                        </span>
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                </Card>
            ))}
        </div>
    );
}
