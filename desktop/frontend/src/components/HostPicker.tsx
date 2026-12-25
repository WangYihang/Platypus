import { FilterMenu } from "@/components/DataTableToolbar";
import { useHostFilter } from "@/lib/queries/hosts";
import { useT } from "@/i18n";

// HostPicker finds one host of a project by its name, as the filters of the lists do.
export default function HostPicker({ projectID, host, onChange, none }: { projectID: string; host: string; onChange: (id: string) => void; /** What it says without a host. */ none?: string }) {
    const t = useT();
    const on = host ? [host] : [];
    const picker = useHostFilter(projectID, on);
    return (
        <div>
            <FilterMenu
                // A new one closes the list when a host is chosen.
                key={host}
                filter={{ ...picker, id: "host", label: String(picker.options?.[0]?.label ?? none ?? t("common:host.choose")), text: t("common:host.find") }}
                on={on}
                set={([id = ""]) => onChange(id)}
            />
        </div>
    );
}
