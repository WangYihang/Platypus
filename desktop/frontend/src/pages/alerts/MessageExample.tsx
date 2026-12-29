import { useState } from "react";

import CopyButton from "@/components/CopyButton";
import Disclosure from "@/components/Disclosure";
import GuideLink from "@/components/GuideLink";
import Mono from "@/components/Mono";
import OptionSelect from "@/components/OptionSelect";
import type { ChannelEvent } from "@/lib/api";

import { eventLabel } from "./kinds";
// Written by a test in internal/alerts from what the server sends.
import messages from "./messageExamples.json";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// A message of a channel of the server names the project with each thing.
function withProjects(of: object) {
    const { project, ...message } = of as { project?: object };
    return Object.fromEntries(Object.entries(message).map(([key, v]) => [key, project && Array.isArray(v) ? v.map((one: object) => ({ ...one, project })) : v]));
}

// MessageExample shows a webhook's message about each thing that the
// channel is told of.
export default function MessageExample({ hostEvents, events, weekly, details, ofServer }: { hostEvents: boolean; events: readonly ChannelEvent[]; weekly: boolean; details: boolean; ofServer: boolean }) {
    const t = useT();
    const [chosen, setChosen] = useState("");
    const about = [
        ...(hostEvents ? [{ value: "host_events", label: t("alerts:example.host_events") }] : []),
        ...events.filter((e) => e in messages).map((e) => ({ value: e, label: eventLabel(e) })),
        ...(weekly ? [{ value: "weekly_summary", label: t("alerts:message.weeklySummary") }] : []),
        { value: "alerts", label: t("alerts:example.alerts") },
    ];
    const { value } = about.find((o) => o.value === chosen) ?? about[0]!;
    const text = JSON.stringify(ofServer ? withProjects(messages[value as keyof typeof messages]) : messages[value as keyof typeof messages], (key, v: unknown) => (key === "details" && !details ? undefined : v), 2);
    return (
        <Disclosure summary={t("alerts:example.title")}>
            <div className="flex flex-wrap items-center justify-between gap-2">
                <OptionSelect aria-label={t("alerts:example.about")} value={value} onChange={setChosen} options={about} />
                <CopyButton text={text} />
            </div>
            {/* It scrolls, so the keyboard has to reach it. */}
            {/* oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
            <pre tabIndex={0} aria-label={t("alerts:example.title")} className="max-h-80 overflow-auto rounded-md border border-border bg-rail p-2 font-mono text-xs">
                {text}
            </pre>
            <p>
                <Trans
                    k="alerts:example.more"
                    parts={{ code: <Mono />, guide: <GuideLink guide="webhook" /> }}
                />
            </p>
        </Disclosure>
    );
}
