import DataList, { type DataListItem } from "@/components/DataList";
import HostLink from "@/components/HostLink";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { KnownMachine, MachineAddress, MachineState } from "@/lib/api";

// STATES are what a machine on a network can be, as the server decides it:
// the first that applies.
export const STATES: Record<MachineState, { label: string; tone?: Tone; means: string }> = {
    no_agent: { label: "No agent", tone: "warning", means: "Nothing the server knows says what it is." },
    host_address: {
        label: "Address of a host",
        means: "A host of this project has its IP address, but reported another MAC: probably that host, or one that took its address over.",
    },
    router: { label: "Router", means: "Hosts send packets for other networks through it." },
    on_server: { label: "Known to this server", means: "The server knows it as a host, but not in this project." },
    expected: { label: "Expected", means: "Someone marked it as known, so it needs no agent." },
    agent: { label: "Has an agent", tone: "success", means: "It is a host of this project." },
};

/** What the project knows of a machine: the state, and the host or the note. */
export function Known({ machine: { state, host_id, host_name, note } }: { machine: KnownMachine }) {
    const project = useCurrentProject();
    if (!state) return <span className="text-text-muted">Not kept</span>;
    return (
        <>
            <Badge tone={STATES[state].tone}>{STATES[state].label}</Badge>
            {host_id && (
                <div className="mt-1 text-xs">
                    <HostLink project={project.slug} id={host_id} name={host_name} />
                </div>
            )}
            {note && <div className="mt-1 max-w-xs text-xs whitespace-normal text-text-secondary wrap-anywhere">{note}</div>}
        </>
    );
}

/** The last address of a machine, with its MAC below. */
export function Machine({ mac, addresses: [first, ...rest], made_up }: { mac: string; addresses: MachineAddress[]; made_up?: boolean }) {
    return (
        <>
            <span className="font-mono text-xs wrap-anywhere">{first?.address ?? mac}</span>
            {rest.length > 0 && <span className="text-xs text-text-muted"> and {rest.length} more</span>}
            <div className="text-xs text-text-muted">
                <span className="font-mono">{mac}</span>
                {made_up && ", made up"}
            </div>
        </>
    );
}

const MADE_UP =
    "Software chose this MAC, not the maker of a network card: a virtual machine, a container, or a phone that hides its own. It may come back with another one, as a new row.";

const ANSWERS_FOR_OTHERS =
    "So many IPv4 addresses behind one MAC mean that it probably answers for other machines, as a router with proxy ARP does. Those cannot be told apart.";

// More IPv4 addresses than one machine is usually given.
const MANY = 8;

// As many addresses as the server keeps for a machine.
const MAX_ADDRESSES = 100;

/** All about a machine, with more of what the caller knows. */
export function MachineDetails({
    machine: { state, addresses, router, made_up },
    more = [],
}: {
    machine: KnownMachine & { addresses: MachineAddress[]; router?: boolean };
    more?: DataListItem[];
}) {
    const items: DataListItem[] = [];
    if (state) items.push({ label: STATES[state].label, value: STATES[state].means });
    items.push({ label: "Addresses", value: <Addresses addresses={addresses} /> });
    if (addresses.filter((a) => !a.address.includes(":")).length > MANY) items.push({ label: "Many addresses", value: ANSWERS_FOR_OTHERS });
    if (router && state !== "router") items.push({ label: "Router", value: STATES.router.means });
    if (made_up) items.push({ label: "MAC", value: MADE_UP });
    return <DataList items={[...items, ...more]} />;
}

function Addresses({ addresses }: { addresses: MachineAddress[] }) {
    return (
        <>
            <ul>
                {addresses.map((a) => (
                    <li key={a.address}>
                        <span className="font-mono text-xs wrap-anywhere">{a.address}</span>{" "}
                        <span className="text-xs text-text-muted">
                            <RelativeTime value={new Date(a.last_seen_unix * 1000)} />
                        </span>
                    </li>
                ))}
            </ul>
            {addresses.length >= MAX_ADDRESSES && <p className="text-text-muted">Only the last {MAX_ADDRESSES} addresses are kept.</p>}
        </>
    );
}
