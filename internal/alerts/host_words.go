package alerts

import (
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// What only a message about one host says (host_message.go).

// byWhom is a sentence with and without the name of whoever did it.
type byWhom struct{ named, nobody translate.Text }

func (b byWhom) in(l translate.Language, who string, args ...any) string {
	if who == "" {
		return b.nobody.In(l, args...)
	}
	return b.named.In(l, append([]any{who}, args...)...)
}

var (
	hostOffline = translate.Both("%s is offline", "%s 离线")
	hostOnline  = translate.Both("%s is online", "%s 上线")
	hostBack    = translate.Both("%s is back online", "%s 恢复在线")

	lastSeenAgo   = translate.Both("last seen %s, %s ago", "最后在线 %s，%s前")
	wasOfflineFor = translate.Both("offline for %s, %s", "离线 %s，%s")
	onlineAt      = translate.Both("online since %s", "上线时间 %s")
	hostRestarted = translate.Both("The host was restarted, it booted at %s", "主机重新启动过，开机时间 %s")
	readAtTime    = translate.Both("%s (as of %s)", "%s（%s 的数据）")

	diskFull         = translate.Both("Disk %s is full: %d%%", "磁盘 %s 已满：%d%%")
	diskHigh         = translate.Both("Disk %s is %d%% full", "磁盘 %s 已用 %d%%")
	diskShort        = translate.Both("%s %d%%", "%s %d%%")
	memoryHigh       = translate.Both("Memory is %d%% used", "内存已用 %d%%")
	memoryShort      = translate.Both("memory %d%%", "内存 %d%%")
	swapHigh         = translate.Both("Swap is %d%% used", "交换空间已用 %d%%")
	swapShort        = translate.Both("swap %d%%", "交换 %d%%")
	oomBeforeOffline = amount{"%d process was ended for lack of memory in the hour before", "%d processes were ended for lack of memory in the hour before", "离线前一小时内有 %d 个进程因内存不足被结束"}
	oomSinceOnline   = amount{"%d process was ended for lack of memory", "%d processes were ended for lack of memory", "有 %d 个进程因内存不足被结束"}
	oomShort         = translate.Both("out of memory", "内存不足")
	serviceFailed    = translate.Both("Service %s failed", "服务 %s 运行失败")
	serviceLoops     = translate.Both("Service %s keeps restarting", "服务 %s 反复重启")
	serviceShort     = translate.Both("%s failed", "%s 异常")
	moreServices     = amount{"%d more service failed", "%d more services failed", "另有 %d 个服务异常"}
	alertsOpen       = amount{"%d alert is open", "%d alerts are open", "%d 条告警未结束"}
	alertsShort      = amount{"%d alert", "%d alerts", "%d 条告警"}
	restartedShort   = translate.Both("restarted", "重新启动过")
	changedShort     = translate.Both("changed: %s", "有变化：%s")

	titleUsage   = translate.Both("Usage before, at %s", "离线前的用量（%s）")
	titleNow     = translate.Both("Now", "现在")
	titleHit     = translate.Both("May be affected", "可能影响")
	titleSteps   = translate.Both("Done through Platypus before", "离线前通过 Platypus 的操作")
	titleChanges = translate.Both("Changes", "变化")
	titleHost    = translate.Both("Host", "主机")

	labelUsage      = translate.Both("Usage", "用量")
	labelSystem     = translate.Both("System", "系统")
	labelKernel     = translate.Both("Kernel", "内核")
	labelHardware   = translate.Both("Hardware", "硬件")
	labelCPUs       = translate.Both("CPUs", "CPU 数")
	labelMemory     = translate.Both("Memory", "内存")
	labelSwap       = translate.Both("Swap", "交换")
	labelLatency    = translate.Both("Latency", "延迟")
	labelTags       = translate.Both("Tags", "标签")
	labelContainers = translate.Both("Containers", "容器")
	labelUptime     = translate.Both("Ran for", "已运行")
	labelAddress    = translate.Both("Address", "地址")
	labelPublic     = translate.Both("Public IP", "公网 IP")
	labelNote       = translate.Both("Note", "备注")
	labelUpdates    = translate.Both("Security updates", "安全更新")

	publicAddress = translate.Both("public %s", "公网 %s")
	runningNow    = amount{"%d running", "%d running", "%d 个运行中"}
	notInstalled  = amount{"%d not installed", "%d not installed", "%d 个未安装"}
	someCPUs      = amount{"%d CPU", "%d CPUs", "%d 核"}
	loadOf        = amount{"load %.1[2]f / %[1]d CPU", "load %.1[2]f / %[1]d CPUs", "负载 %.1[2]f / %[1]d 核"}

	openHost = translate.Both("Open host", "打开主机")
)

const labelAgent = "Agent"

var stepWords = map[string]byWhom{
	storage.WorkTerminal: {translate.Both("%s opened a terminal", "%s 打开了终端"), translate.Both("a terminal was opened", "打开了终端")},
	storage.WorkDesktop:  {translate.Both("%s opened a remote desktop", "%s 打开了远程桌面"), translate.Both("a remote desktop was opened", "打开了远程桌面")},
	storage.StepStop:     {translate.Both("%s stopped the agent", "%s 停止了 agent"), translate.Both("the agent was stopped", "停止了 agent")},
	storage.StepUpgrade:  {translate.Both("%s started an upgrade of the agent", "%s 开始升级 agent"), translate.Both("an upgrade of the agent was started", "开始升级 agent")},
}

var (
	stepTask       = byWhom{translate.Both("%s started the task “%s”", "%s 启动了任务“%s”"), translate.Both("the task “%s” was started", "启动了任务“%s”")}
	stepScript     = byWhom{translate.Both("%s ran the script “%s”", "%s 运行了脚本“%s”"), translate.Both("the script “%s” ran", "运行了脚本“%s”")}
	taskByItself   = translate.Both("a script ran by itself", "脚本自动开始运行")
	scriptByItself = translate.Both("the script “%s” ran by itself", "脚本“%s”自动开始运行")
)

// machineWords are those of the web UI. "unknown" has none.
var machineWords = map[string]translate.Text{
	"bare_metal": translate.Both("Bare metal", "物理机"),
	"vm":         translate.Both("Virtual machine", "虚拟机"),
	"container":  translate.Both("Container", "容器"),
	"laptop":     translate.Both("Laptop", "笔记本电脑"),
	"desktop":    translate.Both("Desktop", "台式机"),
}

// systemName is such as "Ubuntu 24.04".
func systemName(platform, os, version string) string {
	name := notify.OSName(platform, os)
	if name == "" || version == "" {
		return name
	}
	return name + " " + version
}
