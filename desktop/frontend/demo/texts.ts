import { language } from "@/i18n";

const TEXTS = {
    en: {
        notInDemo: "This is not part of the demo.",
        nothingIsSent: "The demo sends no messages, so channels cannot be added, deleted or tested.",
        serverChannel: "Operations",
        hostMessage: {
            title: "{{.Host}} {{if .Online}}is back online{{else}}is offline{{end}}",
            text: "{{if .Bad}}Problems: {{.Bad}}\n{{end}}Last seen: {{.LastSeenText}}\nMemory: {{.MemorySummary}}\nFullest disk: {{.DiskSummary}}",
            bad: "Disk /var is 96% full",
            parts: {
                bad: ["Disk /var is 96% full"],
                groups: [
                    { title: "Usage before (13:02)", rows: [{ label: "Memory", percent: 61, text: "4.9 / 8.0 GiB" }, { label: "/var", percent: 96, high: true }] },
                    { title: "Host", rows: [{ label: "System", text: "Ubuntu 24.04 · x86_64" }] },
                ],
            },
            buttons: ["Open the host"],
            note: "When it is down, move the traffic to web-02 first.",
        },
        signedOut: "You are signed out of the demo.",
        again: "Start again",
        otherWorld: "Start the demo again?",
        otherWorldText: "In English the demo shows an online shop, in Chinese an industrial group. What you changed here is lost.",
        bar: "Demo with made-up data. Nothing leaves this page, and a reload starts it again.",
        barShort: "Demo with made-up data",
        install: "Install",
        website: "Website",
    },
    "zh-CN": {
        notInDemo: "演示不包含此功能。",
        nothingIsSent: "演示不会发送消息，因此不能添加、删除或测试渠道。",
        serverChannel: "运维组",
        hostMessage: {
            title: "{{.Host}} {{if .Online}}恢复在线{{else}}离线{{end}}",
            text: "{{if .Bad}}问题：{{.Bad}}\n{{end}}最后在线：{{.LastSeenText}}\n内存：{{.MemorySummary}}\n使用率最高的磁盘：{{.DiskSummary}}",
            bad: "磁盘 /var 已用 96%",
            parts: {
                bad: ["磁盘 /var 已用 96%"],
                groups: [
                    { title: "离线前的用量（13:02）", rows: [{ label: "内存", percent: 61, text: "4.9 / 8.0 GiB" }, { label: "/var", percent: 96, high: true }] },
                    { title: "主机", rows: [{ label: "系统", text: "Ubuntu 24.04 · x86_64" }] },
                ],
            },
            buttons: ["打开主机"],
            note: "离线时先把流量切换到 web-02。",
        },
        signedOut: "已退出演示。",
        again: "重新开始",
        otherWorld: "重新开始演示？",
        otherWorldText: "中文演示的内容是一家制造业集团，英文演示的内容是一家网店。切换语言后，在此页面所做的更改不会保留。",
        bar: "这是使用虚构数据的演示。数据不会离开此页面，重新加载后恢复初始状态。",
        barShort: "使用虚构数据的演示",
        install: "安装",
        website: "网站",
    },
};

export const texts = (lang: string) => (lang.startsWith("zh") ? TEXTS["zh-CN"] : TEXTS.en);
export const notInDemo = () => texts(language()).notInDemo;
