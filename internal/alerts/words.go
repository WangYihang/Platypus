package alerts

import (
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// The words of messages. The titles and details of alerts are sentences
// (internal/sentence) instead, whose Chinese is that of the web UI.

// amount is a number of things, for one and for many.
type amount struct{ one, many, chinese string }

func (a amount) in(l translate.Language, n int, more ...any) string {
	if n == 1 {
		return translate.Both(a.one, a.chinese).In(l, append([]any{n}, more...)...)
	}
	return translate.Both(a.many, a.chinese).In(l, append([]any{n}, more...)...)
}

var (
	newAlerts    = amount{"%d new alert", "%d new alerts", "%d 条新告警"}
	alertsOver   = amount{"%d alert is over", "%d alerts are over", "%d 条告警已结束"}
	alertsTaken  = amount{"%d alert taken", "%d alerts taken", "%d 条告警开始处理"}
	alertsFreed  = amount{"%d alert given back", "%d alerts given back", "%d 条告警已放弃处理"}
	hostsOffline = amount{"%d host went offline", "%d hosts went offline", "%d 台主机离线"}
	hostsOnline  = amount{"%d host came online", "%d hosts came online", "%d 台主机上线"}

	newlyFailed = amount{"%d check newly failed", "%d checks newly failed", "%d 项新增未通过"}
	fixedChecks = amount{"%d fixed", "%d fixed", "%d 项已修复"}
)

// eventWord is the label of an event, and how a title counts it.
type eventWord struct {
	label  translate.Text
	number amount
}

var eventWords = map[string]eventWord{
	storage.EventHostPending: {
		translate.Both("host waits for approval", "主机等待批准"),
		amount{"%d host waits for approval", "%d hosts wait for approval", "%d 台主机等待批准"},
	},
	storage.EventHostApproved: {
		translate.Both("host approved", "主机已批准"),
		amount{"%d host approved", "%d hosts approved", "%d 台主机已批准"},
	},
	storage.EventBulkTaskEnded: {
		translate.Both("task ended", "任务已结束"),
		amount{"%d task ended", "%d tasks ended", "%d 个任务已结束"},
	},
	storage.EventTerminalOpened: {
		translate.Both("terminal opened", "打开了终端"),
		amount{"%d terminal opened", "%d terminals opened", "打开了 %d 个终端"},
	},
	storage.EventPluginInstalled: {
		translate.Both("plugin installed", "安装了插件"),
		amount{"%d plugin installed", "%d plugins installed", "安装了 %d 个插件"},
	},
	storage.EventPluginUpgraded: {
		translate.Both("plugin upgraded", "升级了插件"),
		amount{"%d plugin upgraded", "%d plugins upgraded", "升级了 %d 个插件"},
	},
	storage.EventEnrollmentTokenCreated: {
		translate.Both("enrollment token created", "创建了注册令牌"),
		amount{"%d enrollment token created", "%d enrollment tokens created", "创建了 %d 个注册令牌"},
	},
	storage.EventInspectionEnded: {
		translate.Both("inspection ended", "巡检已结束"),
		amount{"%d inspection ended", "%d inspections ended", "%d 次巡检已结束"},
	},
	storage.EventServerDiskLow: {
		translate.Both("disk of the server almost full", "服务端磁盘空间不足"),
		amount{"%d disk almost full", "%d disks almost full", "%d 个磁盘空间不足"},
	},
	// A title counts these together.
	storage.EventNewAdmin:          {label: translate.Both("new administrator", "新的管理员")},
	storage.EventProtectionRemoved: {label: translate.Both("second factor removed", "移除第二步验证")},
	storage.EventWideToken:         {label: translate.Both("token with wide rights", "权限较大的令牌")},
	storage.EventNewNetwork:        {label: translate.Both("sign-in from a new network", "从新的网络登录")},
	storage.EventFailedSignIns:     {label: translate.Both("many failed sign-ins", "多次登录失败")},
}

// Titles, links and the frame of a text.
var (
	titleIn      = translate.Both("%s in %s", "%[2]s：%[1]s")
	titleDeleted = translate.Both("Alerts in %s that have been deleted since", "%s：告警已被删除")
	restText     = translate.Both("and %d more, %d in all", "还有 %d 条，共 %d 条")

	wholeServer  = translate.Both("the whole server", "整个服务端")
	projectsWord = amount{"%d project", "%d projects", "%d 个项目"}

	openProjects = translate.Both("Open projects", "查看项目")
	openHosts    = translate.Both("Open hosts", "查看主机")
	openDetails  = translate.Both("Open details", "查看详情")
	openActivity = translate.Both("Open activity", "查看活动")
	openAlerts   = translate.Both("Open alerts", "查看告警")
)

// What only a test says.
var (
	titleTest    = translate.Both("Test message: the channel “%s” works", "测试消息：渠道“%s”可以正常接收")
	titleTestOff = translate.Both("Test message: the channel “%s” is off", "测试消息：渠道“%s”已停用")
	openChannels = translate.Both("Open channel settings", "查看渠道设置")
	testBy       = translate.Both("Sent by %s. ", "由 %s 发送。")
	thisChannel  = translate.Both("This channel", "这个渠道")
	channelOf    = translate.Both("This channel of the project “%s”", "项目“%s”的这个渠道")
	channelTold  = translate.Both("%s receives: %s.", "%s会接收：%s。")
	channelOff   = translate.Both("Its settings work, but it receives nothing until you turn it on.", "发送设置没有问题，但启用后才会接收消息。")
	channelIdle  = translate.Both("%s receives nothing yet. Choose it in an alert rule, or choose other events in its settings.",
		"%s目前不会接收任何消息。请在告警规则中选择它，或在渠道设置中选择其他事件。")
	serverChannelIdle = translate.Both("%s receives nothing yet. Choose what it receives in its settings.", "%s目前不会接收任何消息。请在渠道设置中选择要接收的内容。")

	hostsOnOff    = translate.Both("hosts going online and offline", "主机上线和离线")
	otherEvents   = translate.Both("%d other events (%s, …)", "%d 种其他事件（%s等）")
	theSummary    = translate.Both("the weekly summary", "每周摘要")
	alertsAll     = translate.Both("all alerts", "全部告警")
	alertsOnly    = translate.Both("alerts of %s severity", "严重程度“%s”的告警")
	alertsFrom    = translate.Both("alerts of %s severity or worse", "严重程度“%s”及以上的告警")
	quoted        = translate.Both("“%s”", "“%s”")
	betweenQuoted = translate.Both(", ", "")
	alertsOfRule  = translate.Both("alerts of the rule %s", "规则%s的告警")
	alertsOfRules = translate.Both("alerts of the rules %s", "规则%s的告警")
	alertsOfMore  = translate.Both("alerts of the rules %[1]s and %[2]d more", "规则%[1]s等 %[3]d 条规则的告警")
	alertsOfSome  = amount{"alerts of %d rule", "alerts of %d rules", "%d 条规则的告警"}
)

// What only a weekly summary says. The formats of times are those of package time.
var (
	titleSummary = translate.Both("%s: weekly summary, %s to %s", "%s：%s至%s的每周摘要")
	openOverview = translate.Both("Open overview", "查看概览")

	disksFull        = amount{"Disks nearly full: %d host", "Disks nearly full: %d hosts", "磁盘空间不足：%d 台主机"}
	disksFilling     = amount{"Disks full within 14 days: %d host", "Disks full within 14 days: %d hosts", "磁盘预计 14 天内写满：%d 台主机"}
	updatesMissing   = amount{"Security updates not installed: %d host", "Security updates not installed: %d hosts", "安全更新未安装：%d 台主机"}
	hostsGone        = amount{"Offline for more than a day: %d host", "Offline for more than a day: %d hosts", "离线超过 1 天：%d 台主机"}
	allInOrder       = amount{"Everything is in order, %d host checked", "Everything is in order, %d hosts checked", "一切正常，已检查 %d 台主机"}
	updatesOfHost    = amount{"%d update", "%d updates", "%d 个"}
	alertsOfWeek     = translate.Both("Alerts of the week: %d, still active: %d", "本周告警：%d 条，其中 %d 条仍未结束")
	alertsOfWeekOver = translate.Both("Alerts of the week: %d, all of them over", "本周告警：%d 条，均已结束")
	ofSeverity       = translate.Both("%[2]d %[1]s", "%s %d 条")
	mostFrequent     = translate.Both("Most frequent: %s, %d", "最多的是“%s”：%d 条")
	noHosts          = translate.Both("The project has no hosts.", "项目中没有主机。")
	hostsWithoutData = translate.Both("No data on disks or updates: %d of %d hosts", "没有磁盘或更新数据：%[2]d 台主机中的 %[1]d 台")

	diskUsed   = translate.Both("%s is %d%% full", "%s 已用 %d%%")
	diskFullOn = translate.Both("full around %s", "预计%s前后写满")
	lastSeen   = translate.Both("last seen %s", "最后在线 %s")
	moreHosts  = translate.Both("and %d more", "另有 %d 台")

	dayFormat     = translate.Both("Jan 2", "1月2日")
	dayTimeFormat = translate.Both("Jan 2, 15:04", "1月2日 15:04")
)

// Parts of lines.
var (
	comma     = translate.Both(", ", "，")
	colon     = translate.Both(": ", "：")
	stop      = translate.Both(". ", "。")
	andOthers = translate.Both("%s and %d more", "%[1]s 等")
	betweens  = translate.Both(", ", "、")
	over      = translate.Both("over", "已结束")
	taken     = translate.Both("taken", "处理中")
	online    = translate.Both("online", "上线")
	offline   = translate.Both("offline", "离线")

	manyAlerts    = translate.Both("[%s] %d hosts (%s): %s", "[%s] %d 台主机（%s）：%s")
	manyOffline   = translate.Both("[%s] %d hosts offline: %s", "[%s] %d 台主机离线：%s")
	manyBack      = translate.Both("[%s] %d hosts back online: %s", "[%s] %d 台主机恢复在线：%s")
	manyHosts     = translate.Both("[%s] %d hosts: %s", "[%s] %d 台主机：%s")
	suchAs        = translate.Both("%s, such as: %s", "%s，例如：%s")
	isOver        = translate.Both("It is over by now.", "现已结束。")
	isOverSince   = translate.Both("It is over since %s.", "已于 %s 结束。")
	takenBy       = translate.Both("%s is working on it.", "%s 正在处理。")
	takenByOne    = translate.Both("Somebody is working on it.", "有人正在处理。")
	nobodyHas     = translate.Both("It was given back: nobody is working on it now.", "处理人已放弃处理，目前无人处理。")
	theyAre       = translate.Both("They are %s by now.", "目前均已%s。")
	itIsSince     = translate.Both("It is %s since %s.", "之后在 %[2]s %[1]s。")
	onlineSince   = translate.Both("[%s] %s: since %s", "[%s] %s，上线时间：%s")
	offlineSince  = translate.Both("[%s] %s: last seen %s", "[%s] %s，最后在线：%s")
	beforeVersion = translate.Both("before %s", "原版本 %s")
	likeAnother   = translate.Both("looks like a host that exists", "可能与已有的一台主机相同")
	byToken       = translate.Both("by its token", "由注册令牌自动批准")
	byUser        = translate.Both("by %s", "操作人：%s")
	diskRoom      = translate.Both("%s has %s free of %s", "%s 剩余 %s，共 %s")
	hostsFailed   = translate.Both("%s: %d of %d hosts failed", "%[1]s：%[3]d 台主机中有 %[2]d 台未通过")
	givenUp       = translate.Both("given up before the last host", "巡检提前中止，未检查全部主机")
)

// What only mails say.
var (
	firstTasks   = translate.Both("What to do first", "优先处理")
	weeklyWord   = translate.Both("Weekly summary", "每周摘要")
	testWord     = translate.Both("Test message", "测试消息")
	deletedWord  = translate.Both("Alerts that have been deleted since", "告警已被删除")
	periodOf     = translate.Both("%s to %s", "%s至%s")
	dateFormat   = translate.Both("Jan 2, 2006", "2006年1月2日")
	attachedFile = translate.Both("Attached, %d pages, %d kB", "附件，%d 页，%d kB")
	orOpen       = translate.Both("Or open this link: ", "也可以打开链接：")
	seeAttached  = translate.Both("The attached PDF has the details.", "详情见附件。")
	notAttached  = translate.Both("The PDF report could not be made this time.", "本次未能生成 PDF 报告。")
	reportName   = translate.Both("Weekly report %s %s to %s.pdf", "每周报告-%s-%s至%s.pdf")
	mailLate     = translate.Both("This mail is late: the first of what it tells was due at %s.", "此邮件延迟送达：其中最早的内容应于 %s 发送。")
	mailWhy      = translate.Both("You get this because an admin of the project %s on Platypus entered your address in the channel %s. They can remove it.",
		"Platypus 上项目“%s”的管理员在渠道“%s”中填写了你的地址，因此你会收到此邮件。如需停止接收，请联系项目管理员删除该地址。")
	mailWhyServer = translate.Both("You get this because an administrator of the Platypus server entered your address in the channel %s, which is for all projects. They can remove it.",
		"Platypus 服务端的管理员在用于所有项目的渠道“%s”中填写了你的地址，因此你会收到此邮件。如需停止接收，请联系服务端管理员删除该地址。")
)

// words of values that the web UI has no word for. English shows the value.
var (
	taskPartly = translate.Both("partial", "部分成功")
	tokenTypes = map[string]translate.Text{
		"enrollment_token": translate.Both("enrollment token", "注册令牌"),
		"install_command":  translate.Both("install command", "安装命令"),
	}
)

// taskResult is storage.EventTask.Result in words.
func taskResult(l translate.Language, result string) string {
	if result == "partial" {
		return taskPartly.In(l)
	}
	return l.Word("task_outcome", result, result)
}

// taskHosts is such as "3 succeeded".
func taskHosts(l translate.Language, n int, state string) string {
	return translate.Both("%d %s", "%d 台%s").In(l, n, l.Word("task_outcome", state, state))
}

func severityWord(l translate.Language, severity string) string {
	return l.Word("severity", severity, severity)
}

// ruleName is the name of the rule of an alert. The one that its kind gives
// it is translated.
func ruleName(l translate.Language, a storage.NoticedAlert) string {
	return ruleWord(l, a.Kind, a.RuleName)
}

func ruleWord(l translate.Language, kind, name string) string {
	if DefaultName(kind, name) {
		return l.Word("alert_kind", kind, name)
	}
	return name
}
