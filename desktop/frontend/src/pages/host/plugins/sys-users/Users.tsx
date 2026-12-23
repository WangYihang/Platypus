import { useMemo, useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field, without } from "@/components/tableField";
import { systemOf } from "@/lib/hostSystem";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import { type T, useT, word } from "@/i18n";

interface User {
    username?: string;
    uid?: number;
    fullName?: string;
    home?: string;
    shell?: string;
    isLocked?: boolean;
    groups?: string[];
}

interface Group {
    name?: string;
    gid?: number;
    members?: string[];
}

interface SudoEntry {
    source?: string;
    who?: string;
    how?: string;
}

interface ListUsersResponse extends PluginAnswer {
    users?: User[];
    groups?: Group[];
    sudoers?: SudoEntry[];
}

const status = (u: User) => (u.isLocked ? "locked" : "active");
const statusLabel = (s: string) => word("system:users.states", s);

const userColumns = (t: T): readonly CompleteColumn<User>[] => [
    field("username", t("system:columns.user"), { primary: true }),
    field("uid", "UID", { mono: true, phone: "left" }),
    field("fullName", t("system:users.fullName"), { cut: true }),
    field("shell", t("system:users.shell"), { mono: true, filter: true, phone: "right" }),
    field("home", t("system:users.home"), { mono: true, cut: true }),
    field("isLocked", t("system:columns.status"), {
        text: status,
        label: statusLabel,
        filter: true,
        phone: "beside",
        cell: (u) => <Badge tone={u.isLocked ? "warning" : "success"}>{statusLabel(status(u))}</Badge>,
    }),
    field("groups", t("system:users.groups"), { cut: true, text: (u) => u.groups?.join(", ") }),
];

const groupColumns = (t: T): readonly CompleteColumn<Group>[] => [
    field("name", t("system:users.group"), { primary: true }),
    field("gid", "GID", { mono: true, phone: "left" }),
    field("members", t("system:users.members"), { cut: true, phone: "below", text: (g) => g.members?.join(", ") }),
];

const sudoerColumns = (t: T): readonly CompleteColumn<SudoEntry>[] => [
    field("who", t("system:users.who"), { primary: true }),
    field("how", t("system:users.how"), { cut: true, phone: "below" }),
    field("source", t("system:columns.source"), { mono: true, cut: true }),
];

type View = "users" | "groups" | "sudoers";

export function Users(plugin: PluginUIProps) {
    const t = useT();
    const { posix } = systemOf(plugin.hostOS);
    const columns = useMemo(() => {
        const [users, groups] = [userColumns(t), groupColumns(t)];
        return {
            users: posix ? users : without(users, "uid", "home", "shell"),
            groups: posix ? groups : without(groups, "gid"),
            sudoers: sudoerColumns(t),
        };
    }, [t, posix]);
    const [view, setView] = useState<View>("users");
    const list = {
        plugin,
        method: "list_users",
        toggles: [{ id: "include_system", label: t("system:users.includeSystem") }],
        request: (on: readonly string[]) => ({ include_system: on.includes("include_system") }),
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "users", label: t("system:users.users") },
                    { value: "groups", label: t("system:users.groups") },
                    ...(posix ? [{ value: "sudoers" as const, label: t("system:users.sudoers") }] : []),
                ]}
            />
            {view === "users" && (
                <PluginTable<ListUsersResponse, User>
                    {...list}
                    id="host-users"
                    noun="user"
                    rowsFrom={(r) => r.users}
                    rowID={(u) => `${u.uid} ${u.username}`}
                    columns={columns.users}
                    search={t("system:users.searchUsers")}
                    empty={t("system:users.none")}
                />
            )}
            {view === "groups" && (
                <PluginTable<ListUsersResponse, Group>
                    {...list}
                    id="host-groups"
                    noun="group"
                    rowsFrom={(r) => r.groups}
                    rowID={(g) => `${g.gid} ${g.name}`}
                    columns={columns.groups}
                    search={t("system:users.searchGroups")}
                    empty={t("system:users.noGroups")}
                />
            )}
            {view === "sudoers" && (
                <PluginTable<ListUsersResponse, SudoEntry>
                    {...list}
                    id="host-sudoers"
                    noun="entry"
                    rowsFrom={(r) => r.sudoers}
                    rowID={(s) => JSON.stringify(s)}
                    columns={columns.sudoers}
                    search={t("system:users.search")}
                    empty={t("system:users.noSudoers")}
                />
            )}
        </div>
    );
}
