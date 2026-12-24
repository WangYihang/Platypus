package translate

import "testing"

func TestDetail(t *testing.T) {
	for sent, want := range map[string]string{
		"sda WD40EFRX: 12 sectors cannot be read (4 before)":                                "sda WD40EFRX：12 个扇区无法读取（之前是 4 个）",
		"nvme0n1: it can only be read, 3 % spare, its limit is 10 %":                        "nvme0n1：它只能读取，不能写入，备用块剩余 3%，下限是 10%",
		"md0 (raid1): recover, 40% done":                                                    "md0（raid1）：正在重建，已完成 40%",
		"nginx.service: exit code 127, a program was not found, after 3 automatic restarts": "nginx.service：退出码 127，找不到程序，此前自动重启了 3 次",
		"/b/a.gz of 2026-06-10 04:00 UTC has 1.5 MiB, the 5 before it about 840 MiB":        "/b/a.gz（2026-06-10 04:00 UTC）只有 1.5 MiB，之前的 5 个约为 840 MiB",
		"/crash/x, 2026-06-10 04:00 UTC; ... and 3 more":                                    "/crash/x，2026-06-10 04:00 UTC；……以及另外 3 项",
	} {
		if got, known := Chinese.Detail(sent); got != want || !known {
			t.Errorf("%s: %s, %v; want %s", sent, got, known, want)
		}
		if got, _ := English.Detail(sent); got != sent {
			t.Errorf("English: %s", got)
		}
	}
	const program = "mds: Vulnerable: no microcode"
	if got, known := Chinese.Detail(program); got != program || known {
		t.Errorf("text of a program: %s, %v", got, known)
	}
}
