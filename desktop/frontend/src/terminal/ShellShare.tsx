import { sharedHref } from "@/layout/nav";
import { useShell } from "@/layout/ProjectShell";
import { pageAddress } from "@/lib/clientSetup";
import type { OwnShare } from "@/share/owner";
import ShareButton from "@/share/ShareButton";

import { type ShellEntry, useTerminals } from "./terminals";

/** Shares the terminal of a tab. */
export default function ShellShare({ shell, share }: { shell: ShellEntry; share: OwnShare }) {
    const { projects } = useShell();
    const { open, activate } = useTerminals();
    const project = projects.find((p) => p.id === shell.projectID);
    if (!project) return null;
    return <ShareButton what="terminal" key={shell.id} share={share} link={pageAddress() + sharedHref(project.slug, share.id)} onDone={() => open && activate(shell.id)} />;
}
