import type { ComponentProps } from "react";
import { Link } from "react-router-dom";

import { cn } from "@/lib/cn";
import type { Guide } from "@/lib/docsLinks";
import { helpPath } from "@/lib/guideLinks";
import { inDesktopApp } from "@/platform/desktop";

/** A link to a guide under Help. In a Trans its words come from the text. It opens a tab of its
 *  own, so that a form that is being filled in stays; the desktop app has only one window. */
export default function GuideLink({ guide, className, ...rest }: Omit<ComponentProps<typeof Link>, "to"> & { guide: Guide }) {
    return <Link {...rest} to={helpPath(guide)} target={inDesktopApp() ? undefined : "_blank"} className={cn("underline underline-offset-2", className)} />;
}
