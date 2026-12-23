import { useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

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

const status = (u: User) => (u.isLocked ? "Locked" : "Active");

const USERS: readonly CompleteColumn<User>[] = [
    field("username", "User", { primary: true }),
    field("uid", "UID", { mono: true, phone: "left" }),
    field("fullName", "Full name", { cut: true }),
    field("shell", "Shell", { mono: true, filter: true, phone: "right" }),
    field("home", "Home", { mono: true, cut: true }),
    field("isLocked", "Status", {
        text: status,
        filter: true,
        phone: "beside",
        cell: (u) => <Badge tone={u.isLocked ? "warning" : "success"}>{status(u)}</Badge>,
    }),
    field("groups", "Groups", { cut: true, text: (u) => u.groups?.join(", ") }),
];

const GROUPS: readonly CompleteColumn<Group>[] = [
    field("name", "Group", { primary: true }),
    field("gid", "GID", { mono: true, phone: "left" }),
    field("members", "Members", { cut: true, phone: "below", text: (g) => g.members?.join(", ") }),
];

const SUDOERS: readonly CompleteColumn<SudoEntry>[] = [
    field("who", "Who", { primary: true }),
    field("how", "How", { cut: true, phone: "below" }),
    field("source", "Source", { mono: true, cut: true }),
];

// Windows has neither numbers for its accounts nor sudo.
const notOfWindows = (c: { id?: string }) => c.id !== "uid" && c.id !== "gid";

type View = "users" | "groups" | "sudoers";

const TOGGLES = [{ id: "include_system", label: "Include system accounts" }];

export function Users(plugin: PluginUIProps) {
    const [view, setView] = useState<View>("users");
    const windows = plugin.hostOS === "windows";
    const list = {
        plugin,
        method: "list_users",
        toggles: TOGGLES,
        request: (on: readonly string[]) => ({ include_system: on.includes("include_system") }),
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "users", label: "Users" },
                    { value: "groups", label: "Groups" },
                    ...(windows ? [] : [{ value: "sudoers" as const, label: "Sudoers" }]),
                ]}
            />
            {view === "users" && (
                <PluginTable<ListUsersResponse, User>
                    {...list}
                    id="host-users"
                    noun="user"
                    rowsFrom={(r) => r.users}
                    rowID={(u) => `${u.uid} ${u.username}`}
                    columns={windows ? USERS.filter(notOfWindows) : USERS}
                    search="Search name, group or shell"
                    empty="No accounts but those of the system"
                />
            )}
            {view === "groups" && (
                <PluginTable<ListUsersResponse, Group>
                    {...list}
                    id="host-groups"
                    noun="group"
                    rowsFrom={(r) => r.groups}
                    rowID={(g) => `${g.gid} ${g.name}`}
                    columns={windows ? GROUPS.filter(notOfWindows) : GROUPS}
                    search="Search name or member"
                    empty="No groups but those of the system"
                />
            )}
            {view === "sudoers" && (
                <PluginTable<ListUsersResponse, SudoEntry>
                    {...list}
                    id="host-sudoers"
                    noun="entry"
                    rowsFrom={(r) => r.sudoers}
                    rowID={(s) => JSON.stringify(s)}
                    columns={SUDOERS}
                    search="Search"
                    empty="Nobody may use sudo"
                />
            )}
        </div>
    );
}
