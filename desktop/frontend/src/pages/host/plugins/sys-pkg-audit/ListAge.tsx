import { Link } from "react-router-dom";

import { fromNow } from "@/lib/time";

import type { PluginUIProps } from "../registry";
import { linkClass } from "../shared/FileLink";
import { usePackageSummary } from "./usePackageSummary";
import { useT } from "@/i18n";

// ListAge says how old an answer about updates is, for the live list of them.
export default function ListAge(props: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const t = useT();
    const refreshed = usePackageSummary(props).data?.items.find((i) => i.updates)?.updates?.refreshed_unix;
    return (
        <span>
            {refreshed
                ? t("system:packages.listsRefreshed", { when: fromNow(new Date(refreshed * 1000)) })
                : t("system:packages.listsAgeUnknown")}{" "}
            <Link to="../package-audit" relative="path" className={linkClass}>
                {t("system:views.packageAudit")}
            </Link>
        </span>
    );
}
