import CopyBlock from "@/components/CopyBlock";
import { RC1_AGENTS_DOCS_URL } from "@/lib/docsLinks";
import { useT } from "@/i18n";

// RC1AgentNote says, before an upgrade is started, that it fails for most
// agents of v2.0.0-rc.1, and what works. It shows nothing when none of
// builds is one.
export default function RC1AgentNote({ builds }: { builds: (string | undefined)[] }) {
    const t = useT();
    if (!builds.some((b) => /^v?2\.0\.0-rc\.1$/.test(b ?? ""))) return null;
    return (
        <div className="mt-2 space-y-2" data-testid="rc1-agent-note">
            {t("hosts:rc1.note")}
            {/* i18n-ignore: a shell command */}
            <CopyBlock text="pkill platypus-agent; sh ~/.platypus/agent/reboot-command" />
            <a className="underline" href={RC1_AGENTS_DOCS_URL} target="_blank" rel="noreferrer">
                {t("hosts:rc1.docs")}
            </a>
        </div>
    );
}
