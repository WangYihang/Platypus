import { Link } from "react-router-dom";

import { fromNow } from "@/lib/time";

import type { PluginUIProps } from "../registry";
import { linkClass } from "../shared/FileLink";
import { usePackageSummary } from "./usePackageSummary";

// ListAge says how old an answer about updates is, for the live list of them.
export default function ListAge(props: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const refreshed = usePackageSummary(props).data?.items.find((i) => i.updates)?.updates?.refreshed_unix;
    return (
        <span>
            The host refreshed its package lists {refreshed ? fromNow(new Date(refreshed * 1000)) : "at a time that is not known"}.{" "}
            <Link to="../package-audit" relative="path" className={linkClass}>
                Updates & trust
            </Link>
        </span>
    );
}
