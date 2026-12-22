import { CalendarClock } from "lucide-react";
import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { hostHref } from "@/layout/nav";

import { around } from "./timeline";

interface Props {
    slug: string;
    hostID: string;
    /** Unix seconds. */
    at: number;
    /** With the failed logins, for what is about them. */
    failed?: boolean;
    /** Only the icon, for a row of a table. */
    icon?: boolean;
}

const LABEL = "What happened around this time";

// AroundLink leads to the timeline of the host, from an hour before a time to
// an hour after it.
export default function AroundLink({ slug, hostID, at, failed, icon = false }: Props) {
    return (
        <Button asChild size={icon ? "icon-sm" : "sm"} variant={icon ? "ghost" : "outline"}>
            <Link to={hostHref(slug, hostID, around(at, failed))} {...(icon && { title: LABEL, "aria-label": LABEL })}>
                <CalendarClock />
                {!icon && LABEL}
            </Link>
        </Button>
    );
}
