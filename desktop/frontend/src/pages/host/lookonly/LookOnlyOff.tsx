import CopyBlock from "@/components/CopyBlock";
import { useT } from "@/i18n";
import { lookOnlyOff } from "@/lib/lookOnly";

/** How the option ends: only on the host itself. */
export default function LookOnlyOff({ os }: { os?: string }) {
    const t = useT();
    return (
        <div className="grid gap-2 text-sm text-text-secondary">
            <p>{t(os === "windows" ? "lookOnly:off.windows" : "lookOnly:off.how")}</p>
            <div className="text-left">
                <CopyBlock text={lookOnlyOff(os)} />
            </div>
        </div>
    );
}
