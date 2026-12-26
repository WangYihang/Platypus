import { page } from "@/components/page";
import { useT } from "@/i18n";
import type { Edition } from "@/edition/types";

// The smallest edition that uses every point, for the tests.

export const edition: Edition = {
    SignIn: ({ server, from }) => <a href={`${server}/sample?from=${from}`}><Said /></a>,
    Notices: () => <span role="note"><Said /></span>,
    ServerCards: () => <section aria-label="Sample card" className="pt-[13px]" />,
    adminRoutes: [{ path: "sample", ...page(async () => ({ default: SamplePage }), "sample") }],
};

function Said() {
    return useT()("sample:said");
}

function SamplePage() {
    const t = useT();
    return <h1>{t("sample:title")}</h1>;
}
