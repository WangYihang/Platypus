import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { fleet } from "../world/world";

export function places(): api.HostPlacesResult {
    const groups = Map.groupBy(fleet, placeID);
    return {
        database: true, no_address: { hosts: 0, online: 0 }, unknown: { hosts: 0, online: 0 },
        places: [...groups].map(([id, hosts]) => {
            const { city, province, country, code, lat, lon } = hosts[0]!.facts.place;
            return { id, city, province, country, country_code: code, lat, lon, precision: "city" as const, hosts: hosts.length, online: hosts.filter((h) => h.online).length };
        }),
    };
}

export const placeID = ({ facts: { place } }: Host) => `${place.code}|${place.province}|${place.city}`;
