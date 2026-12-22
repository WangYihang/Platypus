import type { FilterOption, ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { InventoryFinding, Severity } from "@/lib/api";
import { severityTone } from "@/lib/severity";

// Flags mark the rows of an inventory that a rule applies to.

/** The value of the flag filter that stands for any flag. */
const ANY_FLAG = "any";

export const filterOptions = (labels: Record<string, string>): FilterOption[] =>
    Object.entries(labels).map(([value, label]) => ({ value, label }));

export const flagLabel = (labels: Record<string, string>, flag: string) => labels[flag] ?? flag.replaceAll("_", " ");

/** The filter of the API for what the column's filter has. */
export const flagQuery = ([flag]: readonly string[]) => ({
    flagged: flag === ANY_FLAG,
    flag: flag === ANY_FLAG ? undefined : flag,
});

export function flagsColumn<R extends { flags?: { flag: string; severity: Severity }[] }>(
    labels: Record<string, string>,
): ServerColumn<R> {
    return {
        id: "flags",
        header: "Flags",
        phone: "below",
        className: "whitespace-normal",
        filter: { chip: "Flag", single: true, options: [{ value: ANY_FLAG, label: "Any flag" }, ...filterOptions(labels)] },
        cell: (row) =>
            row.flags?.length ? (
                <div className="flex flex-wrap gap-1">
                    {row.flags.map((f) => (
                        <Badge key={f.flag} tone={severityTone(f.severity)}>
                            {flagLabel(labels, f.flag)}
                        </Badge>
                    ))}
                </div>
            ) : (
                <span className="text-text-muted max-md:hidden">None</span>
            ),
    };
}

// ShowFlagged leads from a finding to the rows it is about.
export function ShowFlagged({
    finding,
    labels,
    what,
    show,
}: {
    finding: InventoryFinding;
    labels: Record<string, string>;
    what: string;
    show: (flag: string) => void;
}) {
    const flag = finding.check_id.replace(/^[a-z_]+\./, "");
    // A flag this version does not know has no filter.
    if (!(flag in labels)) return null;
    return (
        <div>
            <Button size="sm" variant="outline" onClick={() => show(flag)}>
                Show the {what}
            </Button>
        </div>
    );
}
