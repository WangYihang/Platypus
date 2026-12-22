import { useMemo, useState } from "react";

import { placed } from "@/components/hostmap/cluster";
import Toolbar from "@/components/Toolbar";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { HostPlaces, Project } from "@/lib/api";

import { PlacesList, PlacesLoaded, PlacesMap, type Shown } from "./HostPlaces";
import HostsViewSwitch from "./HostsViewSwitch";

// MapPanel is where the project's hosts are: the map, and a list of the
// same places beside it. It is loaded, with its data, when it is opened.
export default function MapPanel() {
    const project = useCurrentProject();
    return (
        // The margins are PageBody's: the switch is where the list has it.
        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-4 pt-1 pb-8 md:px-8">
            <Toolbar leading={<HostsViewSwitch value="hosts/map" />} />
            <PlacesLoaded projectID={project.id}>
                {/* The key: one project's places never stand in for another's. */}
                {(data, pollMs) => <MapAndList key={project.id} project={project} data={data} pollMs={pollMs} />}
            </PlacesLoaded>
        </div>
    );
}

function MapAndList({ project, data, pollMs }: { project: Project; data: HostPlaces; pollMs: number }) {
    const places = useMemo(() => placed(data.places), [data.places]);
    const [shown, setShown] = useState<Shown>("all");
    return (
        <div className="flex flex-col gap-3 md:min-h-100 md:flex-1 md:basis-0 md:flex-row">
            <div className="flex h-[50vh] min-h-80 shrink-0 flex-col overflow-clip rounded-lg border border-border bg-rail md:h-auto md:min-w-0 md:flex-1">
                <div className="min-h-0 flex-1">
                    <PlacesMap places={places} shown={shown} onShow={setShown} />
                </div>
                <p className="px-3 py-2 text-xs text-text-muted">
                    Places come from IP addresses and are approximate; behind a proxy or VPN, a host is at its exit.
                    Data: GeoNames, Natural Earth.
                </p>
            </div>
            <PlacesList
                project={project}
                data={data}
                places={places}
                pollMs={pollMs}
                shown={shown}
                onShow={setShown}
                className="shrink-0 rounded-lg border border-border md:w-80 md:overflow-y-auto"
            />
        </div>
    );
}
