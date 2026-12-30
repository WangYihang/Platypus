import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import { useHostContext } from "../../HostContext";
import { useT } from "@/i18n";

export const linkClass = "underline underline-offset-2 hover:text-text-primary";

// useMayOpen says whether the caller may open a file of the host.
export function useMayOpen(): boolean {
    const { access, host } = useHostContext();
    return !host.look_only && access.can("files:read");
}

// FileLink leads from another view of the host to a file in Files. Without
// the permission to read files it is the path alone.
export default function FileLink({ path, children }: { path: string; children?: ReactNode }) {
    const t = useT();
    if (!useMayOpen()) {
        return <span className="font-mono wrap-anywhere">{children ?? path}</span>;
    }
    return (
        <Link
            to={`../files?file=${encodeURIComponent(path)}`}
            relative="path"
            title={t("system:shared.openInFiles")}
            className={`font-mono wrap-anywhere ${linkClass}`}
        >
            {children ?? path}
        </Link>
    );
}
