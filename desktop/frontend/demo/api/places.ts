import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";

export function places(hosts: Host[]): api.HostPlacesResult {
    const groups = Map.groupBy(hosts, placeID);
    return {
        database: true, no_address: { hosts: 0, online: 0 }, unknown: { hosts: 0, online: 0 },
        places: [...groups].map(([id, there]) => {
            const { city, province, country, code, lat, lon } = there[0]!.facts.place;
            return { id, city, province, country, country_code: code, lat, lon, precision: "city" as const, hosts: there.length, online: there.filter((h) => h.online).length };
        }),
    };
}

export const placeID = ({ facts: { place } }: Host) => `${place.code}|${place.province}|${place.city}`;
