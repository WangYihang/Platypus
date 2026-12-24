import { language } from "@/i18n";

const TEXTS = {
    en: {
        notInDemo: "This is not part of the demo.",
        notInDemoMore: "It is in Platypus itself. The demo has the overview, the hosts with their usage, files, services and terminal, alerts and problems.",
        toOverview: "To the overview",
        signedOut: "You are signed out of the demo.",
        again: "Start again",
        bar: "Demo with made-up data. Nothing leaves this page, and a reload starts it again.",
        barShort: "Demo with made-up data",
        try: "Try it: files-01 is nearly full. Find the old backup.",
        install: "Install",
        website: "Website",
    },
    "zh-CN": {
        notInDemo: "演示不包含此功能。",
        notInDemoMore: "Platypus 本身提供此功能。演示包含概览、主机（用量、文件、服务和终端）、告警和故障。",
        toOverview: "前往概览",
        signedOut: "已退出演示。",
        again: "重新开始",
        bar: "这是使用虚构数据的演示。数据不会离开此页面，重新加载后恢复初始状态。",
        barShort: "使用虚构数据的演示",
        try: "试一试：files-01 的磁盘快满了，找出旧的备份。",
        install: "安装",
        website: "网站",
    },
};

export const texts = (lang: string) => (lang.startsWith("zh") ? TEXTS["zh-CN"] : TEXTS.en);
export const notInDemo = () => texts(language()).notInDemo;
