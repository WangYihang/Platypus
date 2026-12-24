import type { ComponentProps } from "react";
import { Link } from "react-router-dom";

import { helpHref } from "@/lib/guideLinks";
import { inDesktopApp } from "@/platform/desktop";

/** A link to a guide under Help, given as "backup.md#restore". It opens a tab of its own, so
 *  that a form that is being filled in stays; the desktop app has only one window. */
export default function HelpLink({ to, ...props }: Omit<ComponentProps<typeof Link>, "to"> & { to: string }) {
    return <Link to={helpHref(to)} target={inDesktopApp() ? undefined : "_blank"} {...props} />;
}
