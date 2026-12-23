import { CalendarClock } from "lucide-react";
import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { hostHref } from "@/layout/nav";

import { around } from "./timeline";
import { useT } from "@/i18n";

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


// AroundLink leads to the timeline of the host, from an hour before a time to
// an hour after it.
export default function AroundLink({ slug, hostID, at, failed, icon = false }: Props) {
    const t = useT();
    const label = t("host:timeline.around");
    return (
        <Button asChild size={icon ? "icon-sm" : "sm"} variant={icon ? "ghost" : "outline"}>
            <Link to={hostHref(slug, hostID, around(at, failed))} {...(icon && { title: label, "aria-label": label })}>
                <CalendarClock />
                {!icon && label}
            </Link>
        </Button>
    );
}
