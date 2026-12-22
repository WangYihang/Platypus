import type { ReactNode } from "react";

// Section is a titled part of a page, with a remark or a control on the
// right of its title.
export default function Section({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
    return (
        <section aria-label={title} className="min-w-0">
            <div className="mb-2 flex min-h-6 flex-wrap items-center justify-between gap-2">
                <h2 className="text-base font-semibold">{title}</h2>
                {aside && <div className="text-xs text-text-secondary">{aside}</div>}
            </div>
            {children}
        </section>
    );
}
