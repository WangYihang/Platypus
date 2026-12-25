import { type ReactNode, useMemo, useState } from "react";
import { Plus } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import CopyBlock from "@/components/CopyBlock";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import SecretDialog from "@/components/SecretDialog";
import StateView from "@/components/StateView";
import { field } from "@/components/tableField";
import Toolbar from "@/components/Toolbar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { deleteDisplay, type DisplayLink, listDisplays } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { defaultServerURL, getActiveServer } from "@/lib/servers";
import { clockTime, fromNow } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";
import { type T, useT } from "@/i18n";

import NewDisplayDialog from "./NewDisplayDialog";

// Displays is the links with which displays on walls show the project. Nobody
// has to sign in there, and nothing else opens with them.
export default function Displays() {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const queryClient = useQueryClient();
    const [adding, setAdding] = useState(false);
    const [made, setMade] = useState<{ name: string; secret: string } | null>(null);
    const [removing, setRemoving] = useState<DisplayLink | null>(null);
    const mayChange = access.can("projects:settings");
    const { data, error, refetch } = useQuery({ queryKey: qk.displays(project.id), queryFn: () => listDisplays(project.id), enabled: mayChange });
    const columns = useMemo(() => columnsOf(t, setRemoving), [t]);
    const changed = () => void queryClient.invalidateQueries({ queryKey: qk.displays(project.id) });

    if (access.known && !mayChange) return <StateView state="denied" what={t("settings:displays.title")} need={access.need("projects:settings")} />;

    async function remove() {
        if (!removing) return;
        await deleteDisplay(project.id, removing.id);
        toast.success(t("settings:displays.removed", { name: removing.name }));
        changed();
    }

    return (
        <>
            <div className="grid gap-4">
                <Toolbar
                    actions={
                        <Button size="sm" onClick={() => setAdding(true)}>
                            <Plus />
                            {t("settings:displays.add")}
                        </Button>
                    }
                >
                    <p className="text-sm text-text-secondary">{t("settings:displays.what")}</p>
                </Toolbar>
                <DataTable<DisplayLink>
                    mode="complete"
                    id="displays"
                    noun="display"
                    state={FIXED_TABLE}
                    columns={columns}
                    rows={data}
                    error={error}
                    refetch={refetch}
                    rowID={(d) => d.id}
                    empty={<StateView state="empty" title={t("settings:displays.none")} description={t("settings:displays.noneNote")} />}
                />
            </div>
            {adding && (
                <NewDisplayDialog
                    projectID={project.id}
                    onClose={() => setAdding(false)}
                    onMade={(display) => {
                        setMade(display);
                        changed();
                    }}
                />
            )}
            {made && <LinkOnce {...made} onClose={() => setMade(null)} />}
            <ConfirmDialog
                open={removing !== null}
                onOpenChange={(o) => !o && setRemoving(null)}
                title={t("settings:displays.removeTitle", { name: removing?.name ?? "" })}
                description={t("settings:displays.removeNote")}
                confirmLabel={t("common:actions.remove")}
                destructive
                onConfirm={remove}
            />
        </>
    );
}

// LinkOnce shows the address of a new link, once.
function LinkOnce({ name, secret, onClose }: { name: string; secret: string; onClose: () => void }) {
    const t = useT();
    return (
        <SecretDialog open title={t("settings:displays.made", { name })} description={t("settings:displays.madeNote")} onSaved={onClose}>
            {/* A browser keeps what follows the # to itself, so no log has it. */}
            <CopyBlock text={`${getActiveServer()?.url ?? defaultServerURL()}/display#${secret}`} />
            <p className="text-sm text-text-secondary">{t("settings:displays.whoHasIt")}</p>
        </SecretDialog>
    );
}

const columnsOf = (t: T, remove: (d: DisplayLink) => void): CompleteColumn<DisplayLink>[] => [
    field("name", t("settings:displays.name"), { primary: true }),
    field("names", t("settings:displays.hostNames"), {
        phone: "below",
        cell: (d) => <Labelled label={t("settings:displays.hostNames")}>{d.names ? t("settings:displays.shown") : t("settings:displays.hidden")}</Labelled>,
    }),
    field("addresses", t("settings:displays.from"), {
        phone: "below",
        text: (d) => d.addresses.join(" "),
        cell: (d) => <Labelled label={t("settings:displays.from")}>{d.addresses.length > 0 ? d.addresses.join(t("common:listComma")) : t("settings:displays.anywhere")}</Labelled>,
    }),
    field("made_by", t("settings:displays.madeBy"), { phone: "below", cell: (d) => <Labelled label={t("settings:displays.madeBy")}>{d.made_by}</Labelled> }),
    {
        id: "used",
        header: t("settings:displays.used"),
        phone: "below",
        cell: (d) => (
            <Labelled label={t("settings:displays.used")}>
                <LastUse display={d} />
            </Labelled>
        ),
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (d) => (
            <Button variant="ghost" size="sm" className="text-danger hover:text-danger" onClick={() => remove(d)}>
                {t("common:actions.remove")}
            </Button>
        ),
    },
];

function LastUse({ display: d }: { display: DisplayLink }) {
    const t = useT();
    if (d.refused) {
        return (
            <Badge tone="warning" className="whitespace-normal">
                {t("settings:displays.refused", { user: d.made_by })}
            </Badge>
        );
    }
    if (!d.last_used_at) return t("settings:displays.never", { ends: clockTime(d.ends_at) ?? "" });
    return (
        <span title={t("settings:displays.ends", { ends: clockTime(d.ends_at) ?? "" })}>
            {fromNow(d.last_used_at)} · <span className="font-mono text-xs">{d.last_used_from}</span>
        </span>
    );
}

// Labelled says what a value is on a phone, where no column does.
function Labelled({ label, children }: { label: string; children: ReactNode }) {
    return (
        <span className="inline-flex flex-wrap gap-x-2">
            <span className="text-text-muted md:hidden">{label}</span>
            {children}
        </span>
    );
}
