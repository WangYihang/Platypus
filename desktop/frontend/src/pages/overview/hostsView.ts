import type { HostPlaces } from "@/lib/api";
import { usePreference } from "@/lib/preferences";
import { useHostPlaces } from "@/lib/queries/hosts";

/** A view of the hosts. */
export type HostsView = "flat" | "globe" | "topology";

/**
 * automaticView is the view that tells the most about these hosts: the graph if
 * most are connected through others, or if a map would have one place or none,
 * and else the flat map of the area they are in. One host behind another is no
 * reason to take away the map of all, and a globe hides half of them.
 */
export function automaticView({ places, no_address, unknown, through_others }: HostPlaces): HostsView {
    const all = [...places, no_address, unknown].reduce((sum, p) => sum + p.hosts, 0);
    return places.length < 2 || through_others * 2 > all ? "topology" : "flat";
}

/** useHostsView is the view that the hosts choose, once their places are asked
 *  for, or the one that somebody chose by hand. */
export function useHostsView(projectID: string, enabled: boolean) {
    const [preference, setPreference] = usePreference("ui.overview.hosts");
    const places = useHostPlaces(projectID, undefined, enabled);
    // The map says that the places could not be loaded, also while it tries again.
    const automatic = places.data ? automaticView(places.data) : places.errorUpdateCount > 0 ? "flat" : undefined;
    return {
        view: preference === "auto" || preference === "map" ? automatic : preference,
        automatic,
        // Who goes back to the view that fits the hosts leaves the choice to them again.
        choose: (v: HostsView) => setPreference(v === automatic ? "auto" : v),
    };
}
