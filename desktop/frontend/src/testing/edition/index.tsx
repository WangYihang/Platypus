import { page } from "@/components/page";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import type { Edition } from "@/edition/types";

// The smallest edition that uses every point, for the tests.

export const edition: Edition = {
    SignIn: ({ server, from }) => <a href={`${server}/sample?from=${from}`}><Said /></a>,
    publicRoutes: [{ path: "/sample-return", ...page(async () => ({ default: SamplePage }), "sample") }],
    AccountCards: () => <section aria-label="Sample account" />,
    OwnPassword: ({ children }) => <section aria-label="Sample password">{children}</section>,
    PasswordAgain: ({ children, proof, onProof }) => (proof ? <p>proof: {proof}</p> : <>{children}<Button type="button" onClick={() => onProof("sample")}>Prove it</Button></>),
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
