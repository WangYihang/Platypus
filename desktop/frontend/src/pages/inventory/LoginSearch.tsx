import type { ServerColumn } from "@/components/DataTable";
import DayField from "@/components/DayField";
import OptionSelect from "@/components/OptionSelect";
import {
    type AuthEventMatch,
    type AuthEventSearchOpts,
    type AuthEventSearchPage,
    authEventSearchParams,
    searchProjectAuthEvents,
} from "@/lib/api";
import { dayToUnix } from "@/lib/time";
import {
    SOURCE_OPTIONS,
    authEventColumns,
    kindOptions,
    resultOptions,
} from "@/pages/host/plugins/sys-logins/authEventColumns";

import SearchPanel, { HostField, SearchField } from "./SearchPanel";
import { type T, t, useT } from "@/i18n";

const BLANK = {
    kind: "",
    result: "",
    source: "",
    user: "",
    remote: "",
    fingerprint: "",
    since: "",
    until: "",
    hosts: [] as readonly string[],
};
type Draft = typeof BLANK;

const toOpts = ({ user, remote, fingerprint, since, until, ...d }: Draft): AuthEventSearchOpts => ({
    ...d,
    user: user.trim(),
    remote: remote.trim(),
    fingerprint: fingerprint.trim(),
    since: dayToUnix(since, false),
    until: dayToUnix(until, true),
});

function loginColumns(t: T): ServerColumn<AuthEventMatch>[] {
    const { user, kind, time, remote, details, source } = authEventColumns(t);
    return [{ ...user, primary: false, phone: "below" }, kind, remote, time, details, { ...source, hidden: true }];
}

const note = ([first]: readonly AuthEventSearchPage[]) => first?.names_hidden && t("inventory:search.namesHidden");

// LoginSearch finds who logged in, tried to, or used sudo, and where from.
export default function LoginSearch() {
    const t = useT();
    return (
        <SearchPanel
            id="login-matches"
            noun="login event"
            kind="auth_events"
            view="logins"
            blank={BLANK}
            fields={(d, change, choose) => {
                const select = (key: "kind" | "result" | "source", label: string, any: string, options: { value: string; label: string }[]) => (
                    <OptionSelect
                        aria-label={label}
                        size="sm"
                        value={d[key]}
                        onChange={(v) => choose({ [key]: v })}
                        options={[{ value: "", label: any }, ...options]}
                    />
                );
                return (
                    <>
                        <SearchField label={t("inventory:column.user")} value={d.user} onChange={(user) => change({ user })} />
                        <SearchField label={t("inventory:search.remote")} value={d.remote} onChange={(remote) => change({ remote })} />
                        <SearchField
                            label={t("inventory:search.fingerprint")}
                            value={d.fingerprint}
                            onChange={(fingerprint) => change({ fingerprint })}
                        />
                        {select("kind", t("inventory:search.kind"), t("inventory:search.allKinds"), kindOptions(t))}
                        {select("result", t("inventory:search.result"), t("inventory:search.anyResult"), resultOptions(t))}
                        {select("source", t("inventory:search.log"), t("inventory:search.allLogs"), SOURCE_OPTIONS)}
                        <DayField label={t("inventory:search.since")} value={d.since} onChange={(since) => change({ since })} />
                        <DayField label={t("inventory:search.until")} value={d.until} onChange={(until) => change({ until })} />
                        <HostField value={d.hosts} onChange={(hosts) => choose({ hosts })} />
                    </>
                );
            }}
            search={(projectID, d, cursor) => searchProjectAuthEvents(projectID, toOpts(d), cursor)}
            columns={loginColumns}
            rowID={(e) => `${e.host_id} ${e.id}`}
            note={note}
            export={{ kind: "auth-events", params: (d) => authEventSearchParams(toOpts(d)) }}
        />
    );
}
