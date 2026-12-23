import DataList, { type DataListItem } from "@/components/DataList";
import HostLink from "@/components/HostLink";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { KnownMachine, MachineAddress, MachineState } from "@/lib/api";
import { useT } from "@/i18n";

// STATES are what a machine on a network can be, as the server decides it:
// the first that applies.
export const STATES: Record<MachineState, Tone | undefined> = {
    no_agent: "warning",
    host_address: undefined,
    router: undefined,
    on_server: undefined,
    expected: undefined,
    agent: "success",
};

/** What the project knows of a machine: the state, and the host or the note. */
export function Known({ machine: { state, host_id, host_name, note } }: { machine: KnownMachine }) {
    const t = useT();
    const project = useCurrentProject();
    if (!state) return <span className="text-text-muted">{t("inventory:machines.notKept")}</span>;
    return (
        <>
            <Badge tone={STATES[state]}>{t(`inventory:machines.state.${state}`)}</Badge>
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
    const t = useT();
    return (
        <>
            <span className="font-mono text-xs wrap-anywhere">{first?.address ?? mac}</span>
            {rest.length > 0 && <span className="text-xs text-text-muted"> {t("inventory:machines.moreAddresses", { n: rest.length })}</span>}
            <div className="text-xs text-text-muted">
                <span className="font-mono">{mac}</span>
                {made_up && t("inventory:machines.madeUp")}
            </div>
        </>
    );
}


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
    const t = useT();
    const items: DataListItem[] = [];
    if (state) items.push({ label: t(`inventory:machines.state.${state}`), value: t(`inventory:machines.means.${state}`) });
    items.push({ label: t("inventory:machines.addresses"), value: <Addresses addresses={addresses} /> });
    if (addresses.filter((a) => !a.address.includes(":")).length > MANY) {
        items.push({ label: t("inventory:machines.manyAddresses"), value: t("inventory:machines.answersForOthers") });
    }
    if (router && state !== "router") items.push({ label: t("inventory:machines.state.router"), value: t("inventory:machines.means.router") });
    if (made_up) items.push({ label: "MAC", value: t("inventory:machines.madeUpWhy") });
    return <DataList items={[...items, ...more]} />;
}

function Addresses({ addresses }: { addresses: MachineAddress[] }) {
    const t = useT();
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
            {addresses.length >= MAX_ADDRESSES && <p className="text-text-muted">{t("inventory:machines.addressesKept", { n: MAX_ADDRESSES })}</p>}
        </>
    );
}
