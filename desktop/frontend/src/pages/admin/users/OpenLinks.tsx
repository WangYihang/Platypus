import { type ReactNode, useMemo, useState } from "react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Section from "@/components/Section";
import { field } from "@/components/tableField";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { type OpenLink, type RoleChoice, deleteAccountLink, listAccountLinks } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
import { roleName, roleUntil } from "@/lib/useRoles";
import { FIXED_TABLE } from "@/lib/useTableState";
import { type T, useT } from "@/i18n";
import { personName } from "@/lib/personName";

const recipientOf = (l: OpenLink) => l.username ?? l.recipient ?? "";

// OpenLinks lists the links that nobody has used yet, if there are any.
export default function OpenLinks({ roles }: { roles: readonly RoleChoice[] | undefined }) {
    const t = useT();
    const queryClient = useQueryClient();
    const [takeBack, setTakeBack] = useState<OpenLink | null>(null);
    const { data: links, error, refetch } = useQuery({ queryKey: qk.accountLinks(), queryFn: listAccountLinks });
    const columns = useMemo(() => linkColumns(t, roles, setTakeBack), [t, roles]);
    if (!error && !links?.length) return null;

    async function confirm() {
        if (!takeBack) return;
        await deleteAccountLink(takeBack.id);
        toast.success(t("admin:links.takenBack"));
        void queryClient.invalidateQueries({ queryKey: qk.accountLinks() });
    }

    return (
        <Section title={t("admin:links.title")} aside={t("admin:links.whenUsed")}>
            <DataTable<OpenLink>
                mode="complete"
                id="account-links"
                noun="link"
                state={FIXED_TABLE}
                columns={columns}
                rows={links}
                error={error}
                refetch={refetch}
                rowID={(l) => l.id}
                empty={null}
            />
            <ConfirmDialog
                open={takeBack !== null}
                onOpenChange={(o) => !o && setTakeBack(null)}
                title={t("admin:links.takeBackTitle", { recipient: takeBack ? recipientOf(takeBack) : "" })}
                description={t("admin:links.takeBackNote")}
                confirmLabel={t("admin:links.takeBack")}
                destructive
                onConfirm={confirm}
            />
        </Section>
    );
}

const linkColumns = (t: T, roles: readonly RoleChoice[] | undefined, takeBack: (l: OpenLink) => void): CompleteColumn<OpenLink>[] => [
    field("recipient", t("admin:links.recipient"), { primary: true, text: recipientOf }),
    field("kind", t("admin:links.kind"), { phone: "beside", cell: (l) => t(`admin:links.kinds.${l.kind}`) }),
    { id: "gives", header: t("admin:links.gives"), phone: "below", cell: (l) => givesText(t, roles, l) },
    field("made_by", t("admin:links.madeBy"), { phone: "below", cell: (l) => <Labelled label={t("admin:links.madeBy")}>{personName(t, l.made_by, t("admin:links.nobody"))}</Labelled> }),
    {
        ...field("expires_at", t("admin:links.until"), {
            phone: "below",
            cell: (l) =>
                l.refused ? (
                    <Badge tone="warning" className="whitespace-normal">
                        {l.refused === "maker" ? t("admin:links.refused.maker", { user: personName(t, l.made_by, t("admin:links.nobody")) }) : t("admin:links.refused.changed")}
                    </Badge>
                ) : (
                    <Labelled label={t("admin:links.until")}>{clockTime(l.expires_at)}</Labelled>
                ),
        }),
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (l) => (
            <Button variant="ghost" size="sm" className="text-danger hover:text-danger" onClick={() => takeBack(l)}>
                {t("admin:links.takeBack")}
            </Button>
        ),
    },
];

// Labelled says what a value is on a phone, where no column does.
function Labelled({ label, children }: { label: string; children: ReactNode }) {
    return (
        <span className="inline-flex gap-2">
            <span className="md:hidden">{label}</span>
            {children}
        </span>
    );
}

function givesText(t: T, roles: readonly RoleChoice[] | undefined, l: OpenLink): string {
    if (l.kind === "password") return t(l.remove_passkeys ? "admin:links.givesPasswordOnly" : "admin:links.givesPassword");
    const parts = l.projects.map((p) => roleUntil({ project: p.name, role: roleName(roles, p.role), endsAt: p.ends_at, hosts: p }));
    if (l.other_projects > 0) parts.push(t("admin:users.projects.notSeen", { n: l.other_projects }));
    return parts.join(t("common:comma")) || t("admin:links.noProject");
}
