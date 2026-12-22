import { Link } from "react-router-dom";

import { hostHref } from "@/layout/nav";
import { hostName } from "@/lib/hostName";

interface Props {
    /** The project's slug. */
    project: string;
    id: string;
    name?: string;
    /** The view of the host to open. */
    view?: string;
}

// HostLink is the host a row of a list is about.
export default function HostLink({ project, id, name, view }: Props) {
    return (
        <Link to={hostHref(project, id, view)} className="font-medium text-text-primary hover:underline">
            {hostName({ hostname: name, id })}
        </Link>
    );
}
