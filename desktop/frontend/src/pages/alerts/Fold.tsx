import type { ReactNode } from "react";

import Disclosure from "@/components/Disclosure";
import { useT } from "@/i18n";

/** Fold is a part of the dialog that says on one line what is on in it. */
export default function Fold({ title, on, none, children }: { title: string; on: readonly string[]; /** What it says when nothing is on. */ none: string; children: ReactNode }) {
    const t = useT();
    return (
        <Disclosure
            summary={
                <>
                    <span className="font-medium">{title}</span>{" "}
                    <span className="min-w-0 flex-1 truncate text-text-muted">{on.join(t("common:comma")) || none}</span>
                </>
            }
        >
            {children}
        </Disclosure>
    );
}
