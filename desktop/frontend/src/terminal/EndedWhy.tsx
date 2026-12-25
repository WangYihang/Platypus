import { useEffect, useState } from "react";

import { type HostActPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { EndedByAct } from "@/share/ActStrips";
import { type ShownAct, withEnd } from "@/share/acts";

/** Why a terminal ended, with who did it. That it is done is often told after the end. */
export default function EndedWhy({ why, acts }: { why: string; acts: ShownAct[] }) {
    const [told, setTold] = useState(acts);
    useEffect(() => onNotify(NotifyEvent.HostActEnded, (data) => setTold((before) => withEnd(before, data as HostActPayload))), []);
    return (
        <>
            <EndedByAct acts={told} />
            <p>{why}</p>
        </>
    );
}
