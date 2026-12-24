import Card from "@/components/Card";
import { useT } from "@/i18n";
import type { AccessLevels } from "@/lib/api";

import { toggled } from "./levels";
import LevelRow from "./LevelRow";
import PermissionBox from "./PermissionBox";

interface Props {
    levels: AccessLevels;
    permissions: readonly string[];
    held: ReadonlySet<string>;
    describe: (permission: string) => string;
    /** Whether permissions for the whole server make sense here. */
    server: boolean;
    onChange: (permissions: string[]) => void;
}

// PermissionsForm is what a role or a token can do, by kinds of things.
export default function PermissionsForm({ levels, permissions, held, describe, server, onChange }: Props) {
    const t = useT();
    const on = (list: readonly string[]) => list.filter((p) => permissions.includes(p));
    const boxes = (title: string, note: string | undefined, list: readonly string[]) =>
        list.length > 0 && (
            <Card header={title} actions={note && <span className="text-xs text-text-secondary">{note}</span>}>
                <div role="group" aria-label={title} className="-my-1.5 divide-y divide-border">
                    {list.map((p) => (
                        <PermissionBox
                            key={p}
                            permission={p}
                            what={describe(p)}
                            checked={permissions.includes(p)}
                            held={held.has(p)}
                            onChange={(checked) => onChange(toggled(permissions, p, checked))}
                        />
                    ))}
                </div>
            </Card>
        );
    return (
        <>
            <Card header={t("access:may")}>
                {levels.levels.map((level) => (
                    <LevelRow
                        key={level.kind}
                        level={level}
                        permissions={permissions}
                        held={held}
                        describe={describe}
                        onChange={onChange}
                    />
                ))}
            </Card>
            {boxes(t("access:oneByOne"), t("access:oneByOneNote"), levels.one_by_one)}
            {boxes(t("access:server"), undefined, server ? levels.server : on(levels.server))}
            {boxes(t("access:unused"), t("access:unusedNote"), on(levels.unused))}
        </>
    );
}
