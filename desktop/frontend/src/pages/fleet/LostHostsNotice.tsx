import { useMutation } from "@tanstack/react-query";

import CopyBlock from "@/components/CopyBlock";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { type HostFilterValues, issueInstallArtifact } from "@/lib/api";
import { useHostSummary } from "@/lib/queries/hosts";
import { useServerAddresses } from "@/lib/queries/serverAddresses";
import { sameAddress, serverAddress } from "@/lib/serverAddress";
import { useAccess } from "@/lib/useAccess";

const DAY_S = 86_400;

function Command({ what, text }: { what: string; text?: string }) {
    return text ? (
        <>
            <p>{what}</p>
            <CopyBlock text={text} />
        </>
    ) : null;
}

/** The address that the hosts know, if all are offline as this page is at another.
 *  Not while they may still come back after a stop of the server. */
function useLostAddress(projectID: string, here: string | undefined, values?: HostFilterValues): string | undefined {
    const { data: counts } = useHostSummary(projectID);
    const known = values?.last_address;
    if (!counts || counts.waiting > 0 || !known || !here || sameAddress(known, here)) return undefined;
    return values.status.some((s) => s.value === "offline" && s.count > 0) ? known : undefined;
}

// LostHostsNotice is for hosts that are all offline because they only know an
// address that the server had before.
export default function LostHostsNotice({ projectID, values }: { projectID: string; values?: HostFilterValues }) {
    const t = useT();
    const { can } = useAccess(projectID);
    const here = serverAddress();
    const known = useLostAddress(projectID, here, values);
    const addresses = useServerAddresses();
    const commands = useMutation({
        mutationFn: async (v: HostFilterValues) => {
            // The next install command needs it too.
            if (addresses.missing) await addresses.use();
            const all = v.os.reduce((n, os) => n + os.count, 0);
            const windows = v.os.find((os) => os.value === "windows")?.count ?? 0;
            const make = async (target_os: string, hosts: number) =>
                hosts > 0
                    ? (await issueInstallArtifact(projectID, { server_endpoint: here, target_os, max_uses: hosts, ttl_seconds: DAY_S })).install_command
                    : undefined;
            return { unix: await make("", all - windows), windows: await make("windows", windows) };
        },
    });
    if (!values || !known || !here) return null;
    return (
        <Alert
            tone="warning"
            title={t("hosts:lost.title", { known, here })}
            action={
                can("hosts:enroll") &&
                !commands.data && (
                    <Button size="sm" loading={commands.isPending} onClick={() => commands.mutate(values)}>
                        {t("hosts:lost.make")}
                    </Button>
                )
            }
        >
            <p>{t("hosts:lost.why", { known })}</p>
            {commands.error && <InlineError error={commands.error} />}
            {commands.data && (
                <div className="mt-2 grid gap-2">
                    <Command what={t("hosts:lost.run")} text={commands.data.unix} />
                    <Command what={t("hosts:lost.runWindows")} text={commands.data.windows} />
                    <p>{t("hosts:lost.keeps", { here })}</p>
                </div>
            )}
        </Alert>
    );
}
