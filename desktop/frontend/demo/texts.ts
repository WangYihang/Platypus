import { language } from "@/i18n";

const TEXTS = {
    en: {
        notInDemo: "This is not part of the demo.",
        nothingIsSent: "The demo sends no messages, so channels cannot be added, deleted or tested.",
        serverChannel: "Operations",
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
