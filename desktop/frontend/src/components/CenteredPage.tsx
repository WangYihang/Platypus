import type { ReactNode } from "react";

// CenteredPage is a narrow column in the middle of an empty page, for
// login and first setup.
export default function CenteredPage({ children }: { children: ReactNode }) {
    return (
        <main className="flex min-h-screen items-center justify-center bg-main p-6 text-text-primary">
            <div className="w-110 max-w-full">{children}</div>
        </main>
    );
}
