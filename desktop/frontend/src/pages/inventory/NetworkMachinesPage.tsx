import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Pencil, Radar } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import HostLink from "@/components/HostLink";
import IconButton from "@/components/IconButton";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { projectHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type MachineState,
    type NetworkMachine,
    type NetworkMachinesPage as MachinesPage,
    listNetworkMachines,
    markNetworkMachine,
} from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { sortOf, useTableState } from "@/lib/useTableState";

import NotUpdated from "./NotUpdated";
import { Known, Machine, MachineDetails, STATES } from "./machines";
import { locale, type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { StillHere } from "@/components/useAction";

const FILTERS = ["state"] as const;
const NEWEST = { id: "last_seen", desc: true };
const ALL = Object.keys(STATES) as MachineState[];
// What the page is for, so what it shows until a state is chosen.
const WITHOUT_AGENT = ALL.filter((s) => s !== "agent");

const at = (unix: number) => <RelativeTime value={new Date(unix * 1000)} />;

// NetworkMachinesPage is what the hosts of the project saw on their networks,
// first of all what has no agent (#490).
export default function NetworkMachinesPage() {
    const t = useT();
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const [marking, setMarking] = useState<NetworkMachine | null>(null);
    const state = useTableState(FILTERS, NEWEST);
    const chosen = state.filters.state;
    const states: readonly string[] = chosen.length > 0 ? chosen : WITHOUT_AGENT;
    const sort = sortOf(state, SORTED, NEWEST);
    const query = { state: states, q: state.q.trim(), sort: sort.id, desc: sort.desc };
    const page = usePagedList<NetworkMachine, MachinesPage>(
        qk.networkMachines(project.id, query),
        (cursor) => listNetworkMachines(project.id, query, cursor),
        { keepPrevious: true },
    );
    const { first } = page;
    const counts = first?.counts;
    const canMark = !!first?.can_mark;
    const columns = useMemo(
        () => machineColumns(t, project.slug, counts ?? {}, canMark ? setMarking : undefined),
        [t, project.slug, counts, canMark],
    );
    const agents = chosen.length === 0 ? (counts?.agent ?? 0) : 0;
    return (
        <PageBody>
            <NotUpdated kinds={["neighbours"]} />
            {first && <Notices page={first} />}
            <DataTable<NetworkMachine>
                key={project.id}
                mode="server"
                id="network-machines"
                noun="machine"
                state={state}
                columns={columns}
                page={page}
                total={counts && states.reduce((n, s) => n + (counts[s as MachineState] ?? 0), 0)}
                rowID={(m) => m.mac}
                search={t("inventory:machines.search")}
                detail={(m) => <Details machine={m} slug={project.slug} />}
                notice={
                    agents > 0 && (
                        <p className="text-xs text-text-muted">
                            {t("inventory:machines.leftOut", { count: agents })}{" "}
                            <Button variant="link" size="xs" className="px-0" onClick={() => state.setFilter("state", ALL)}>
                                {t("inventory:machines.showAll")}
                            </Button>
                        </p>
                    )
                }
                empty={<Nothing page={first} />}
            />
            {marking && (
                <MarkDialog
                    machine={marking}
                    projectID={project.id}
                    close={() => setMarking(null)}
                    done={() => {
                        void queryClient.invalidateQueries({ queryKey: qk.networkMachines(project.id) });
                        void queryClient.invalidateQueries({ queryKey: ["hostNeighbours", project.id] });
                    }}
                />
            )}
        </PageBody>
    );
}

function Notices({ page }: { page: MachinesPage }) {
    const t = useT();
    const project = useCurrentProject();
    const { can } = useAccess(project.id);
    return (
        <>
            {!page.collecting && (
                <Alert
                    title={t("inventory:machines.off")}
                    action={
                        can("inventory:policy") && (
                            <Button asChild size="sm" variant="outline">
                                <Link to={projectHref(project.slug, "settings/collection")}>{t("inventory:machines.openCollection")}</Link>
                            </Button>
                        )
                    }
                >
                    {t("inventory:machines.offWhy")}
                    {page.kept > 0 && t("common:space") + t("inventory:machines.offKept")}
                </Alert>
            )}
            {page.kept >= page.limit && (
                <Alert tone="warning" title={t("inventory:machines.full")}>
                    {t("inventory:machines.fullWhy", { n: page.limit.toLocaleString(locale()) })}
                </Alert>
            )}
        </>
    );
}

function Nothing({ page }: { page?: MachinesPage }) {
    const t = useT();
    if (page && page.kept > 0) {
        return (
            <StateView
                state="empty"
                icon={<Radar />}
                title={t("inventory:machines.allKnown")}
                description={t("inventory:machines.allKnownWhy")}
            />
        );
    }
    return (
        <StateView
            state="empty"
            icon={<Radar />}
            title={t("inventory:machines.none")}
            description={t(page?.collecting ? "inventory:machines.noneYet" : "inventory:machines.noneOff")}
        />
    );
}

const SORTED = [
    { id: "first_seen", sort: true },
    { id: "last_seen", sort: true },
];

const machineColumns = (
    t: T,
    slug: string,
    counts: MachinesPage["counts"],
    mark?: (m: NetworkMachine) => void,
): ServerColumn<NetworkMachine>[] => [
    { id: "machine", header: t("inventory:column.machine"), primary: true, cell: (m) => <Machine {...m} /> },
    {
        id: "state",
        header: t("inventory:machines.knownAs"),
        phone: "below",
        cell: (m) => <Known machine={m} />,
        filter: { options: ALL.map((s) => ({ value: s, label: t(`inventory:machines.state.${s}`), count: counts[s] ?? 0 })) },
    },
    {
        id: "seen_by",
        header: t("inventory:machines.seenBy"),
        phone: "left",
        cell: ({ seen_by: [first], seen_by_total: total }) =>
            first && (
                <>
                    <HostLink project={slug} id={first.id} name={first.name} view="neighbours" />
                    {total > 1 && <span className="text-xs text-text-muted"> {t("inventory:moreHosts", { n: total - 1 })}</span>}
                </>
            ),
    },
    {
        id: "first_seen",
        header: t("inventory:machines.firstSeen"),
        sort: true,
        className: "text-text-secondary",
        cell: (m) => at(m.first_seen_unix),
    },
    {
        id: "last_seen",
        header: t("inventory:machines.lastSeen"),
        sort: true,
        phone: "right",
        className: "text-text-secondary",
        cell: (m) => at(m.last_seen_unix),
    },
    ...(mark
        ? [
              {
                  id: "actions",
                  header: t("inventory:column.actions"),
                  actions: true,
                  phone: "below" as const,
                  cell: (m: NetworkMachine) =>
                      m.state === "expected" ? (
                          <IconButton label={t("inventory:machines.changeNote", { mac: m.mac })} icon={<Pencil />} onClick={() => mark(m)} />
                      ) : (
                          m.state !== "agent" && (
                              <Button size="sm" variant="outline" onClick={() => mark(m)}>
                                  {t("inventory:machines.mark")}
                              </Button>
                          )
                      ),
              },
          ]
        : []),
];

function Details({ machine: m, slug }: { machine: NetworkMachine; slug: string }) {
    const t = useT();
    const more = m.seen_by_total - m.seen_by.length;
    return (
        <MachineDetails
            machine={m}
            more={[
                {
                    label: t("inventory:machines.seenBy"),
                    value: (
                        <span className="flex flex-wrap gap-x-3">
                            {m.seen_by.map((h) => (
                                <HostLink key={h.id} project={slug} id={h.id} name={h.name} view="neighbours" />
                            ))}
                            {more > 0 && <span className="text-text-muted">{t("inventory:moreHosts", { n: more })}</span>}
                        </span>
                    ),
                },
                ...(m.marked_at_unix
                    ? [
                          {
                              label: t("inventory:machines.marked"),
                              value: (
                                  <Trans
                                      k="inventory:machines.markedBy"
                                      values={{ who: m.marked_by || t("inventory:machines.someone") }}
                                      parts={{ time: at(m.marked_at_unix) }}
                                  />
                              ),
                          },
                      ]
                    : []),
            ]}
        />
    );
}

function MarkDialog({
    machine,
    projectID,
    close,
    done,
}: {
    machine: NetworkMachine;
    projectID: string;
    close: () => void;
    done: () => void;
}) {
    const t = useT();
    const [note, setNote] = useState(machine.note ?? "");
    const marked = machine.state === "expected";
    // The dialog shows what goes wrong, for both of its buttons.
    const [remove, setRemove] = useState(false);
    const save = async (here: StillHere) => {
        await markNetworkMachine(projectID, machine.mac, { expected: !remove, note: remove ? "" : note.trim() });
        toast.success(t(remove ? "inventory:machines.unmarked" : "inventory:machines.isMarked"));
        if (here()) close();
        done();
    };
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && close()}
            title={t(remove ? "inventory:machines.unmarkTitle" : marked ? "inventory:machines.expectedTitle" : "inventory:machines.mark")}
            description={
                remove
                    ? t("inventory:machines.unmarkWhy")
                    : t("inventory:machines.markWhy", { address: machine.addresses[0]?.address ?? "", mac: machine.mac })
            }
            submitLabel={t(remove ? "inventory:machines.unmark" : marked ? "common:actions.save" : "inventory:machines.mark")}
            onSubmit={save}
            extraActions={
                marked &&
                !remove && (
                    <Button type="button" variant="outline" onClick={() => setRemove(true)}>
                        {t("inventory:machines.unmark")}
                    </Button>
                )
            }
        >
            {!remove && (
                <Field label={t("inventory:machines.note")} hint={t("inventory:machines.noteHint")}>
                    <Input placeholder={t("inventory:machines.noteExample")} value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} autoFocus />
                </Field>
            )}
        </FormDialog>
    );
}
