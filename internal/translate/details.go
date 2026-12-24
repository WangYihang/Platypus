package translate

import (
	"regexp"
	"strings"
)

// detail is a form of the details of a problem, which internal/hostfacts
// writes in English and stores without codes. The Chinese has its values as
// %s, or numbered in another order.
type detail struct{ english, chinese string }

// What a value of a form may be. %v is a form itself, and %w one or any text.
var detailValues = map[string]string{"%s": `(.+?)`, "%v": `(.+?)`, "%w": `(.+?)`, "%d": `(\d+)`, "%t": `(\d{4}-\d\d-\d\d \d\d:\d\d UTC)`}

// details are tried in this order, so a form is before those that take more.
var details = []detail{
	// Backups.
	{"The last change of the newest, %s, was at %t, more than %v ago", "最新的文件 %s 最后修改于 %s，已超过 %s"},
	{"The last good run of %s was at %t, more than %v ago", "%s 最近一次成功运行是在 %s，已超过 %s"},
	{"systemd does not know the unit %s", "systemd 找不到单元 %s"},
	{"The directory of %s is missing", "%s 所在的目录不存在"},
	{"No file matches %s", "没有文件匹配 %s"},
	{"The last run of %s failed, and no good one is known", "%s 最近一次运行失败，也没有成功运行的记录"},
	{"%s had no good run since %t, when the check began", "%s 从 %s 开始检查以来没有成功运行过"},
	{"%s of %t is empty", "%s（%s）是空的"},
	{"%s of %t has %v, less than %v", "%s（%s）只有 %s，小于 %s"},
	{"%s of %t has %v, the %d before it about %v", "%s（%s）只有 %s，之前的 %s 个约为 %s"},
	{"%d hours", "%s 小时"},
	{"%d days", "%s 天"},
	{"%d bytes", "%s 字节"},
	{"%s KiB", "%s KiB"},
	{"%s MiB", "%s MiB"},
	{"%s GiB", "%s GiB"},
	{"%s TiB", "%s TiB"},

	// Services.
	{"exit code %d", "退出码 %s"},
	{"ended by signal %d (%s)", "被信号 %s（%s）终止"},
	{"ended by signal %d", "被信号 %s 终止"},
	{"crashed with signal %d (%s)", "因信号 %s（%s）崩溃"},
	{"crashed with signal %d", "因信号 %s 崩溃"},
	{"%w, after %d automatic restarts", "%s，此前自动重启了 %s 次"},
	{"automatic restarts in the last 15 minutes: %d", "最近 15 分钟内自动重启了 %s 次"},
	{"it ended by itself", "它自己退出了"},
	{"a command before or after the main program failed", "主程序之前或之后的命令失败了"},
	{"no reason known", "原因未知"},
	{"it did not start or stop in time", "启动或停止超时"},
	{"out of memory", "内存不足"},
	{"it stopped answering the watchdog", "它不再响应 watchdog"},
	{"it was started too often in a short time", "短时间内启动次数过多"},
	{"systemd could not prepare its start", "systemd 无法为它做好启动准备"},
	{"it did not report its start as expected", "它没有按预期报告启动完成"},
	{"a program could not be executed", "有程序无法执行"},
	{"a program was not found", "找不到程序"},
	{"its working directory could not be opened", "无法打开它的工作目录"},
	{"the program could not be started", "程序无法启动"},
	{"its group does not exist", "它的用户组不存在"},
	{"its user does not exist", "它的用户不存在"},
	{"its sandbox could not be set up", "无法建立它的沙箱"},

	// Hardware.
	{"%d sectors cannot be read (%d before)", "%s 个扇区无法读取（之前是 %s 个）"},
	{"%d sectors cannot be read", "%s 个扇区无法读取"},
	{"%d errors that it could not correct (%d before)", "%s 个它无法纠正的错误（之前是 %s 个）"},
	{"%d sectors replaced (%d before)", "已替换 %s 个扇区（之前是 %s 个）"},
	{"%d errors on the cable (%d before)", "%s 个线缆错误（之前是 %s 个）"},
	{"%d % of the writes it is made for", "写入量已达设计值的 %s%%"},
	{"%d °C, its limit is %d °C", "%s °C，上限是 %s °C"},
	{"over its own limit", "超过了它自己的上限"},
	{"%d % spare, its limit is %d %", "备用块剩余 %s%%，下限是 %s%%"},
	{"few spare blocks are left", "备用块所剩不多"},
	{"its temperature is out of bounds", "温度超出范围"},
	{"it is not reliable any more", "它已不再可靠"},
	{"it can only be read", "它只能读取，不能写入"},
	{"its cache is not safe when the power fails", "断电时缓存中的数据不安全"},
	{"its persistent memory is not reliable", "它的持久内存不可靠"},
	{"it expects to fail", "它预计自己即将损坏"},
	{"%d uncorrected errors", "%s 个未能纠正的错误"},
	{"%d corrected errors", "%s 个已纠正的错误"},
	{"%d of %d devices missing", "缺少 %s 个设备，共 %s 个"},
	{"%d missing", "缺少 %s 块磁盘"},
	{"broken", "已损坏"},
	{"state not known", "状态未知"},
	{"resync", "正在同步"},
	{"recover", "正在重建"},
	{"reshape", "正在重组"},
	{"%d% done", "已完成 %s%%"},
	{"offline", "离线"},
	{"transport-offline", "连接已断开"},
	{"dead", "已失效"},
	{"the kernel is tainted with %s", "内核带有污染标记 %s"},
	{"%d times", "%s 次"},
	{"running %s, installed %s", "正在运行 %s，已安装 %s"},
	{"Vulnerable", "存在漏洞"},

	// What several of them have around these.
	{"... and %d more", "……以及另外 %s 项"},
	{"%s (ZFS): %w", "%s（ZFS）：%s"},
	{"%s (%s): %v", "%s（%s）：%s"},
	{"%s: %v", "%s：%s"},
	{"%s, %t", "%s，%s"},
	{"%v, %v", "%s，%s"},
}

type detailForm struct {
	english *regexp.Regexp
	verbs   []string
	chinese string
}

var detailForms = func() []detailForm {
	verb := regexp.MustCompile(`%[svwdt]`)
	out := make([]detailForm, len(details))
	for i, d := range details {
		pattern := verb.ReplaceAllStringFunc(regexp.QuoteMeta(d.english), func(v string) string { return detailValues[v] })
		out[i] = detailForm{regexp.MustCompile("^" + pattern + "$"), verb.FindAllString(d.english, -1), d.chinese}
	}
	return out
}()

// Detail is the detail of a problem in l. known is false when a part of it has
// no form, such as text of a program: that part stays as it was sent.
func (l Language) Detail(sent string) (text string, known bool) {
	if l != Chinese {
		return sent, true
	}
	if text, known = chineseDetail(sent); known {
		return text, true
	}
	lines := strings.Split(sent, "; ")
	known = true
	for i, line := range lines {
		text, ok := chineseDetail(line)
		lines[i], known = text, known && ok
	}
	return strings.Join(lines, "；"), known
}

// chineseDetail is sent itself when it has no form.
func chineseDetail(sent string) (text string, known bool) {
	for _, form := range detailForms {
		if text, ok := form.chineseOf(sent); ok {
			return text, true
		}
	}
	return sent, false
}

func (f *detailForm) chineseOf(sent string) (string, bool) {
	found := f.english.FindStringSubmatch(sent)
	if found == nil {
		return "", false
	}
	values := make([]any, len(f.verbs))
	for i, verb := range f.verbs {
		value := found[i+1]
		if verb == "%v" || verb == "%w" {
			text, known := chineseDetail(value)
			if !known && verb == "%v" {
				return "", false
			}
			value = text
		}
		values[i] = value
	}
	return Both("", f.chinese).In(Chinese, values...), true
}
