import CopyButton from "@/components/CopyButton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { PackageUpdates } from "@/lib/api";
import { useT } from "@/i18n";

const heading = "mb-1 text-sm text-text-secondary";
const hint = "mt-1 text-xs text-text-secondary";

// PackageChanges is everything that a check for updates found on one host, or
// that an install did there.
export default function PackageChanges({ updates }: { updates: PackageUpdates }) {
    const t = useT();
    const { changes = [], held = [], kept_files: kept = [], log } = updates;
    return (
        <>
            {changes.length > 0 && (
                <section aria-label={t("tasks:updates.packages")}>
                    <h3 className={heading}>{t("tasks:updates.packages")}</h3>
                    <div className="max-h-[50dvh] overflow-auto rounded-md border border-border">
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead>{t("tasks:updates.package")}</TableHead>
                                    <TableHead>{t("tasks:updates.from")}</TableHead>
                                    <TableHead>{t("tasks:updates.to")}</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody className="font-mono text-xs">
                                {changes.map((c, i) => (
                                    // A kernel is there in several versions.
                                    <TableRow key={`${c.name} ${i}`}>
                                        <TableCell className="break-all whitespace-normal">{c.name}</TableCell>
                                        <TableCell className="break-all whitespace-normal text-text-secondary">
                                            {c.from ?? <span className="font-sans">{t("tasks:updates.newPackage")}</span>}
                                        </TableCell>
                                        <TableCell className="break-all whitespace-normal">
                                            {c.to ?? <span className="font-sans text-warning">{t("tasks:updates.removedPackage")}</span>}
                                        </TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    </div>
                </section>
            )}
            <Names title={t("tasks:updates.heldLabel")} names={held} />
            <Names title={t("tasks:updates.keptLabel")} names={kept} note={t("tasks:updates.keptHint")} />
            {log && (
                <section aria-label={t("tasks:updates.log")}>
                    <div className="flex items-center justify-between gap-2">
                        <h3 className={heading}>{t("tasks:updates.log")}</h3>
                        <CopyButton iconOnly text={log} label={t("tasks:copyStream", { stream: t("tasks:updates.log") })} />
                    </div>
                    <pre className="max-h-[40dvh] overflow-auto rounded-md border border-border bg-surface p-3 font-mono text-xs break-all whitespace-pre-wrap">
                        {log}
                    </pre>
                    <p className={hint}>{t("tasks:updates.logHint")}</p>
                </section>
            )}
        </>
    );
}

function Names({ title, names, note }: { title: string; names: readonly string[]; note?: string }) {
    if (names.length === 0) return null;
    return (
        <section aria-label={title}>
            <h3 className={heading}>{title}</h3>
            <ul className="font-mono text-xs break-all">
                {names.map((name) => (
                    <li key={name}>{name}</li>
                ))}
            </ul>
            {note && <p className={hint}>{note}</p>}
        </section>
    );
}
