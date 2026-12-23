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
import { plural } from "@/pages/fleet/agentUpgrades";

import { Known, Machine, MachineDetails, STATES } from "./machines";

const FILTERS = ["state"] as const;
const NEWEST = { id: "last_seen", desc: true };
const ALL = Object.keys(STATES) as MachineState[];
// What the page is for, so what it shows until a state is chosen.
const WITHOUT_AGENT = ALL.filter((s) => s !== "agent");

const at = (unix: number) => <RelativeTime value={new Date(unix * 1000)} />;

// NetworkMachinesPage is what the hosts of the project saw on their networks,
// first of all what has no agent (#490).
export default function NetworkMachinesPage() {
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
        () => machineColumns(project.slug, counts ?? {}, canMark ? setMarking : undefined),
        [project.slug, counts, canMark],
    );
    const agents = chosen.length === 0 ? (counts?.agent ?? 0) : 0;
    return (
        <PageBody>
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
                search="Search address, MAC or note"
                detail={(m) => <Details machine={m} slug={project.slug} />}
                notice={
                    agents > 0 && (
                        <p className="text-xs text-text-muted">
                            {plural(agents, "machine that has an agent is", "machines that have an agent are")} left out.{" "}
                            <Button variant="link" size="xs" className="px-0" onClick={() => state.setFilter("state", ALL)}>
                                Show all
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
                        setMarking(null);
                        void queryClient.invalidateQueries({ queryKey: qk.networkMachines(project.id) });
                        void queryClient.invalidateQueries({ queryKey: ["hostNeighbours", project.id] });
                    }}
                />
            )}
        </PageBody>
    );
}

function Notices({ page }: { page: MachinesPage }) {
    const project = useCurrentProject();
    const { can } = useAccess(project.id);
    return (
        <>
            {!page.collecting && (
                <Alert
                    title="Neighbours are not collected"
                    action={
                        can("inventory:policy") && (
                            <Button asChild size="sm" variant="outline">
                                <Link to={projectHref(project.slug, "settings/collection")}>Open data collection</Link>
                            </Button>
                        )
                    }
                >
                    Linux hosts can report which machines answered them on their own networks. This is off by default, because it lists the
                    phones and computers of people too, with the times they were there. Nothing is sent into the network.
                    {page.kept > 0 && " What was collected before stays."}
                </Alert>
            )}
            {page.kept >= page.limit && (
                <Alert tone="warning" title="The list is full">
                    A project keeps {page.limit.toLocaleString()} machines, and new ones are not added. An admin of the server can set after how
                    many days machines that were not seen again are deleted.
                </Alert>
            )}
        </>
    );
}

function Nothing({ page }: { page?: MachinesPage }) {
    if (page && page.kept > 0) {
        return (
            <StateView
                state="empty"
                icon={<Radar />}
                title="Every machine seen has an agent"
                description="Only machines that a host talked to are seen, so quiet ones can be missing."
            />
        );
    }
    return (
        <StateView
            state="empty"
            icon={<Radar />}
            title="No machines yet"
            description={
                page?.collecting
                    ? "They appear when Linux hosts with a current agent were asked for their neighbours, at the next collection."
                    : "Switch the collection on to see which machines on the networks of your hosts have no agent."
            }
        />
    );
}

const SORTED = [
    { id: "first_seen", sort: true },
    { id: "last_seen", sort: true },
];

const machineColumns = (
    slug: string,
    counts: MachinesPage["counts"],
    mark?: (m: NetworkMachine) => void,
): ServerColumn<NetworkMachine>[] => [
    { id: "machine", header: "Machine", primary: true, cell: (m) => <Machine {...m} /> },
    {
        id: "state",
        header: "Known as",
        phone: "below",
        cell: (m) => <Known machine={m} />,
        filter: { options: ALL.map((s) => ({ value: s, label: STATES[s].label, count: counts[s] ?? 0 })) },
    },
    {
        id: "seen_by",
        header: "Seen by",
        phone: "left",
        cell: ({ seen_by: [first], seen_by_total: total }) =>
            first && (
                <>
                    <HostLink project={slug} id={first.id} name={first.name} view="neighbours" />
                    {total > 1 && <span className="text-xs text-text-muted"> and {total - 1} more</span>}
                </>
            ),
    },
    {
        id: "first_seen",
        header: "First seen",
        sort: true,
        className: "text-text-secondary",
        cell: (m) => at(m.first_seen_unix),
    },
    {
        id: "last_seen",
        header: "Last seen",
        sort: true,
        phone: "right",
        className: "text-text-secondary",
        cell: (m) => at(m.last_seen_unix),
    },
    ...(mark
        ? [
              {
                  id: "actions",
                  header: "Actions",
                  actions: true,
                  phone: "below" as const,
                  cell: (m: NetworkMachine) =>
                      m.state === "expected" ? (
                          <IconButton label={`Change the note of ${m.mac}`} icon={<Pencil />} onClick={() => mark(m)} />
                      ) : (
                          m.state !== "agent" && (
                              <Button size="sm" variant="outline" onClick={() => mark(m)}>
                                  Mark as expected
                              </Button>
                          )
                      ),
              },
          ]
        : []),
];

function Details({ machine: m, slug }: { machine: NetworkMachine; slug: string }) {
    const more = m.seen_by_total - m.seen_by.length;
    return (
        <MachineDetails
            machine={m}
            more={[
                {
                    label: "Seen by",
                    value: (
                        <span className="flex flex-wrap gap-x-3">
                            {m.seen_by.map((h) => (
                                <HostLink key={h.id} project={slug} id={h.id} name={h.name} view="neighbours" />
                            ))}
                            {more > 0 && <span className="text-text-muted">and {more} more</span>}
                        </span>
                    ),
                },
                ...(m.marked_at_unix ? [{ label: "Marked", value: <>by {m.marked_by || "someone"} {at(m.marked_at_unix)}</> }] : []),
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
    const [note, setNote] = useState(machine.note ?? "");
    const marked = machine.state === "expected";
    // The dialog shows what goes wrong, for both of its buttons.
    const [remove, setRemove] = useState(false);
    const save = async () => {
        await markNetworkMachine(projectID, machine.mac, { expected: !remove, note: remove ? "" : note.trim() });
        toast.success(remove ? "No longer marked" : "Marked as expected");
        done();
    };
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && close()}
            title={remove ? "Remove the mark?" : marked ? "Expected machine" : "Mark as expected"}
            description={
                remove
                    ? "The machine is listed again as what it was before, and the note is deleted."
                    : `${machine.addresses[0]?.address ?? ""} ${machine.mac} needs no agent. It stays in the list, with your note.`
            }
            submitLabel={remove ? "Remove mark" : marked ? "Save" : "Mark as expected"}
            onSubmit={save}
            extraActions={
                marked &&
                !remove && (
                    <Button type="button" variant="outline" onClick={() => setRemove(true)}>
                        Remove mark
                    </Button>
                )
            }
        >
            {!remove && (
                <Field label="What it is" hint="Optional, for everyone who can see the list.">
                    <Input placeholder="Printer, 2nd floor" value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} autoFocus />
                </Field>
            )}
        </FormDialog>
    );
}
