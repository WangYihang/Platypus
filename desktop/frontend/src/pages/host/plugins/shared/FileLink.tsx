import type { ReactNode } from "react";
import { Link } from "react-router-dom";

export const linkClass = "underline underline-offset-2 hover:text-text-primary";

// FileLink leads from another view of the host to a file in Files.
export default function FileLink({ path, children }: { path: string; children?: ReactNode }) {
    return (
        <Link
            to={`../files?file=${encodeURIComponent(path)}`}
            relative="path"
            title="Open in Files"
            className={`font-mono wrap-anywhere ${linkClass}`}
        >
            {children ?? path}
        </Link>
    );
}
