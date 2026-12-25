import type { WindowsTexts } from "./windows_texts";

/** The groups that the rules of the firewall belong to. */
const RULES: [string, string][] = [
    ["Core Networking", "核心网络"], ["Destination Unreachable", "无法访问目标"], ["Dynamic Host Configuration Protocol", "动态主机配置协议"], ["Internet Group Management Protocol", "Internet 组管理协议"], ["Neighbor Discovery Advertisement", "邻居发现播发"], ["Group Policy", "组策略"],
    ["Delivery Optimization", "传递优化"], ["File and Printer Sharing", "文件和打印机共享"], ["Echo Request", "回显请求"], ["Spooler Service", "后台打印程序服务"], ["Remote Desktop", "远程桌面"], ["User Mode", "用户模式"], ["Shadow", "阴影"],
    ["Windows Remote Management", "Windows 远程管理"], ["Remote Event Log Management", "远程事件日志管理"], ["Remote Service Management", "远程服务管理"], ["Remote Volume Management", "远程卷管理"], ["Virtual Disk Service", "虚拟磁盘服务"], ["Secure World Wide Web Services", "安全万维网服务"], ["HTTPS Traffic-In", "HTTPS 流入量"],
    ["Connected User Experiences and Telemetry", "已连接的用户体验和遥测"], ["Windows Device Management Sync Client", "Windows 设备管理同步客户端"], ["Windows Defender Firewall Remote Management", "Windows Defender 防火墙远程管理"],
];

export const CHINESE: WindowsTexts = {
    running: (service) => `${service} 服务处于 正在运行 状态。`,
    stopped: (service) => `${service} 服务处于 停止 状态。`,
    startType: (service, onDemand) => `${service} 服务的启动类型从 ${onDemand ? "自动启动 更改为 按需启动" : "按需启动 更改为 自动启动"}。`,
    uptime: (seconds) => `系统启动时间为 ${seconds} 秒。`,
    synchronized: (source) => `时间服务现在用时间源 ${source} 同步系统时间。`,
    installed: (update) => `安装成功: Windows 成功安装以下更新: ${update}`,
    started: (time) => `操作系统已在系统时间 ${time} 启动。`,
    bootType: "启动类型为 0x0。",
    logStarted: "事件日志服务已启动。",
    dcom: "应用程序-特定 权限设置并未向在应用程序容器 不可用 SID (不可用)中运行的地址 LocalHost (使用 LRPC) 中的用户 NT AUTHORITY\\SYSTEM SID (S-1-5-18)授予针对 CLSID 为 {2593F8B9-4EAF-457C-B68A-50F6B8EA6B54}、APPID 为 {15C20B67-12E7-4BB6-92BB-7AFF07997402} 的 COM 服务器应用程序的 本地 激活 权限。此安全权限可以使用组件服务管理工具进行修改。",
    definitions: "Microsoft Defender Antivirus 安全智能更新 - KB2267602 - 当前通道(广泛)",
    pending: "2026-12 Microsoft server operating system version 21H2 累积更新，适合基于 x64 的系统 (KB5133464)",
    firewall: (rule) => RULES.reduce((text, [english, chinese]) => text.replace(english, chinese), rule).replace(" (", "("),
    network: "以太网",
    ipconfig: (ip, gateway) => `\nWindows IP 配置\n\n以太网适配器 以太网:\n\n   IPv4 地址 . . . . . . . . . . . . : ${ip}\n   子网掩码  . . . . . . . . . . . . : 255.255.255.0\n   默认网关. . . . . . . . . . . . . : ${gateway}\n`,
    date: (year, month, day, hour, minute) => `${year}/${month}/${day} ${hour}:${minute}`,
    levels: ["错误", "警告", "信息"],
};
