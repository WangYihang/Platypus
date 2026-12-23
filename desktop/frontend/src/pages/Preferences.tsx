import { useEffect, useState } from "react";
import { RotateCcw } from "lucide-react";
import { useT, word } from "@/i18n";
import { toast } from "sonner";
import { leafText } from "@/lib/displayValue";

import Card from "../components/Card";
import PageShell from "../components/PageShell";
import SettingRow from "../components/SettingRow";
import LanguageSelect from "@/components/LanguageSelect";
import {
    PreferenceDefs,
    preferenceDefaults,
    resetPreference,
    usePreference,
} from "../lib/preferences";
import {
    notificationAvailability,
    requestNotificationPermission,
    showTestNotification,
    type NotificationAvailability,
} from "../lib/hostNotifications";

import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import OptionSelect from "@/components/OptionSelect";

// Preferences is the *client-local* settings surface. Storage scope is
// "this browser × this server profile" (see lib/preferences.ts), which
// is why it lives at /preferences (top-level, account-flavoured)
// rather than under /projects/:slug/settings — switching projects
// must not reset these, and they don't sync across browsers / devices.
//
// Four tabs:
//   · Display       — UI density, default Fleet view, Activities default range
//   · Terminal      — xterm font size, cursor blink, scrollback
//   · Behaviour     — confirmation prompts and other ad-hoc client flags
//   · Notifications — browser permission + host-online desktop alerts
//
// Every value flows through usePreference / writePreference; no server
// round-trip. To add a preference: declare it in PreferenceDefs +
// DEFAULTS in lib/preferences.ts and add a SettingRow here.
export default function Preferences() {
    const t = useT();
    return (
        <PageShell
            title={t("preferences:title")}
            subtitle={t("preferences:subtitle")}
        >
            <div className="max-w-180">
                <Tabs defaultValue="display">
                    <TabsList
                        data-testid="preferences-tabs"
                        className="mb-4"
                    >
                        <TabsTrigger value="display">{t("preferences:tabs.display")}</TabsTrigger>
                        <TabsTrigger value="terminal">{t("preferences:tabs.terminal")}</TabsTrigger>
                        <TabsTrigger value="behaviour">{t("preferences:tabs.behaviour")}</TabsTrigger>
                        <TabsTrigger value="notifications">
                            {t("preferences:tabs.notifications")}
                        </TabsTrigger>
                    </TabsList>
                    <TabsContent value="display" className="space-y-4">
                        <DisplayTab />
                    </TabsContent>
                    <TabsContent value="terminal" className="space-y-4">
                        <TerminalTab />
                    </TabsContent>
                    <TabsContent value="behaviour" className="space-y-4">
                        <BehaviourTab />
                    </TabsContent>
                    <TabsContent value="notifications" className="space-y-4">
                        <NotificationsTab />
                    </TabsContent>
                </Tabs>
            </div>
        </PageShell>
    );
}

function DisplayTab() {
    const t = useT();
    const [density, setDensity] = usePreference("ui.density");
    const [activitiesRange, setActivitiesRange] = usePreference(
        "ui.activities.defaultRange",
    );

    return (
        <Card header={t("preferences:tabs.display")}>
            <LanguageRow />

            <SettingRow
                htmlFor="pref-1"
                label={t("preferences:density.label")}
                description={t("preferences:density.description")}
            >
                <OptionSelect
                    id="pref-1"
                    size="sm"
                    className="w-45"
                    value={density}
                    onChange={(v) => setDensity(v as PreferenceDefs["ui.density"])}
                    options={[
                        { value: "comfortable", label: t("preferences:density.comfortable") },
                        { value: "compact", label: t("preferences:density.compact") },
                    ]}
                />
            </SettingRow>

            <SettingRow
                htmlFor="pref-3"
                label={t("preferences:range.label")}
                description={t("preferences:range.description")}
            >
                <OptionSelect
                    id="pref-3"
                    size="sm"
                    className="w-45"
                    value={activitiesRange}
                    onChange={(v) => setActivitiesRange(v as PreferenceDefs["ui.activities.defaultRange"])}
                    options={[
                        { value: "24h", label: t("preferences:range.24h") },
                        { value: "7d", label: t("preferences:range.7d") },
                        { value: "30d", label: t("preferences:range.30d") },
                        { value: "all", label: t("preferences:range.all") },
                    ]}
                />
            </SettingRow>

            <ResetRow
                keys={[
                    "ui.density",
                    "ui.tables.columns",
                    "ui.activities.defaultRange",
                ]}
            />
        </Card>
    );
}

function TerminalTab() {
    const t = useT();
    const [fontSize, setFontSize] = usePreference("terminal.fontSize");
    const [cursorBlink, setCursorBlink] = usePreference("terminal.cursorBlink");
    const [scrollback, setScrollback] = usePreference("terminal.scrollback");

    return (
        <Card header={t("preferences:tabs.terminal")}>
            <SettingRow
                htmlFor="pref-4"
                label={t("preferences:fontSize.label")}
                description={t("preferences:fontSize.description")}
            >
                <Input
                    id="pref-4"
                    type="number"
                    min={9}
                    max={28}
                    value={fontSize}
                    onChange={(e) => {
                        const n = parseInt(e.target.value, 10);
                        if (Number.isFinite(n)) setFontSize(clamp(n, 9, 28));
                    }}
                    className="h-8 w-[100px]"
                />
            </SettingRow>

            <SettingRow
                htmlFor="pref-5"
                label={t("preferences:cursor.label")}
                description={t("preferences:cursor.description")}
            >
                <Switch
                    id="pref-5"
                    checked={cursorBlink}
                    onCheckedChange={(v) => setCursorBlink(v)}
                />
            </SettingRow>

            <SettingRow
                htmlFor="pref-6"
                label={t("preferences:scrollback.label")}
                description={t("preferences:scrollback.description")}
            >
                <Input
                    id="pref-6"
                    type="number"
                    min={500}
                    max={50000}
                    step={500}
                    value={scrollback}
                    onChange={(e) => {
                        const n = parseInt(e.target.value, 10);
                        if (Number.isFinite(n)) setScrollback(clamp(n, 500, 50000));
                    }}
                    className="h-8 w-[120px]"
                />
            </SettingRow>

            <ResetRow
                keys={[
                    "terminal.fontSize",
                    "terminal.cursorBlink",
                    "terminal.scrollback",
                ]}
            />
        </Card>
    );
}

function BehaviourTab() {
    const t = useT();
    const [confirmDelete, setConfirmDelete] = usePreference("ui.confirmDelete");

    return (
        <Card header={t("preferences:tabs.behaviour")}>
            <SettingRow
                htmlFor="pref-7"
                label={t("preferences:confirmDelete.label")}
                description={t("preferences:confirmDelete.description")}
            >
                <Switch
                    id="pref-7"
                    checked={confirmDelete}
                    onCheckedChange={(v) => setConfirmDelete(v)}
                />
            </SettingRow>

            <ResetRow keys={["ui.confirmDelete"]} />
        </Card>
    );
}

function NotificationsTab() {
    const t = useT();
    const [hostOnline, setHostOnline] = usePreference("notifications.hostOnline");
    const [permission, setPermission] = useState<NotificationAvailability>(() =>
        notificationAvailability(),
    );

    // Browser permission lives outside React; re-read it when the user
    // comes back from the browser's site-settings UI.
    useEffect(() => {
        const refresh = () => setPermission(notificationAvailability());
        window.addEventListener("focus", refresh);
        document.addEventListener("visibilitychange", refresh);
        return () => {
            window.removeEventListener("focus", refresh);
            document.removeEventListener("visibilitychange", refresh);
        };
    }, []);

    const granted = permission === "granted";

    const onToggle = async (next: boolean) => {
        if (!next) {
            setHostOnline(false);
            return;
        }
        const result = await requestNotificationPermission();
        setPermission(result);
        if (result === "granted") {
            setHostOnline(true);
            return;
        }
        if (result === "denied") {
            toast.error(t("preferences:notifications.hostOnline.denied"));
        } else if (result === "unsupported") {
            toast.error(t("preferences:notifications.hostOnline.unsupported"));
        } else {
            toast.error(t("preferences:notifications.hostOnline.notGranted"));
        }
    };

    return (
        <Card header={t("preferences:tabs.notifications")}>
            <SettingRow
                htmlFor="pref-8"
                label={t("preferences:notifications.hostOnline.label")}
                description={
                    <>
                        {t("preferences:notifications.hostOnline.description")}
                        <br />
                        {t("preferences:notifications.hostOnline.permission", {
                            status: t(
                                `preferences:notifications.hostOnline.status.${permission}`,
                            ),
                        })}
                    </>
                }
            >
                <Switch
                    id="pref-8"
                    checked={hostOnline && granted}
                    disabled={permission === "unsupported"}
                    onCheckedChange={(v) => {
                        void onToggle(v);
                    }}
                />
            </SettingRow>

            <SettingRow
                htmlFor="pref-9"
                label={t("preferences:notifications.test.label")}
                description={t("preferences:notifications.test.description")}
            >
                <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!hostOnline || !granted}
                    onClick={() => {
                        if (!showTestNotification()) {
                            toast.error(t("preferences:notifications.hostOnline.notGranted"));
                        }
                    }}
                >
                    {t("preferences:notifications.test.button")}
                </Button>
            </SettingRow>

            <ResetRow keys={["notifications.hostOnline"]} />
        </Card>
    );
}

function ResetRow({ keys }: { keys: Array<keyof PreferenceDefs> }) {
    const t = useT();
    const onReset = () => {
        keys.forEach((k) => resetPreference(k));
        toast.success(t("preferences:defaults.done", { count: keys.length }));
    };

    const defaultsSummary = keys
        .map((k) => t("preferences:defaults.item", { name: labelFor(k), value: formatValue(preferenceDefaults[k]) }))
        .join(" · ");

    return (
        <div className="flex flex-wrap items-center justify-between gap-4 pt-3">
            <span className="text-xs text-text-muted" title={defaultsSummary}>
                {t("preferences:defaults.all", { values: defaultsSummary })}
            </span>
            <Button variant="outline" size="sm" onClick={onReset}>
                <RotateCcw />
                {t("preferences:defaults.reset")}
            </Button>
        </div>
    );
}

function labelFor(k: keyof PreferenceDefs): string {
    const name = k.split(".").slice(-1)[0];
    return word("preferences:defaults.name", name);
}

function formatValue(v: PreferenceDefs[keyof PreferenceDefs]): string {
    if (typeof v === "boolean") return word("preferences:defaults.value", v ? "on" : "off");
    // Not every preference is a primitive — ui.files.columnWidths is a
    // Record<string, number> — so String(v) would render "[object
    // Object]" here.
    return word("preferences:defaults.value", leafText(v));
}

function clamp(n: number, lo: number, hi: number): number {
    return Math.max(lo, Math.min(hi, n));
}

// LanguageRow is here and not in a header: a language is chosen once.
function LanguageRow() {
    const t = useT();
    return (
        <SettingRow
            htmlFor="pref-10"
            label={t("common:language")}
            description={t("preferences:language.hint")}
        >
            <LanguageSelect id="pref-10" size="sm" className="w-45" />
        </SettingRow>
    );
}
