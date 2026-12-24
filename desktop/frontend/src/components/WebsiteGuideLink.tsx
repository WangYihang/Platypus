import type { ComponentProps } from "react";

import type { Guide } from "@/lib/docsLinks";
import { useGuideURL } from "@/lib/useGuideURL";
import { cn } from "@/lib/cn";

interface Props extends Omit<ComponentProps<"a">, "href" | "target" | "rel"> {
    guide: Guide;
    /** Instead of the version that the server runs. */
    version?: string;
    /** The server's address, where none is chosen yet. */
    server?: string;
}

/** A link to a guide on the website, for what Help cannot show: a guide of another version,
 *  or one for somebody who has not signed in. In a Trans its words come from the text. */
export default function WebsiteGuideLink({ guide, version, server, className, children, ...rest }: Props) {
    const url = useGuideURL(server);
    return (
        // noreferrer: the website must not learn the server's address.
        <a {...rest} href={url(guide, version)} target="_blank" rel="noopener noreferrer" className={cn("underline underline-offset-2", className)}>
            {children}
        </a>
    );
}
