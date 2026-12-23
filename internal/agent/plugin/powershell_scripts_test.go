package plugin

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// What the PowerShell scripts of plugins may call. They run as SYSTEM and only
// read, so a command or method that is not here needs a reason, not only an
// entry.
var (
	readingCommands = strings.Fields(`ConvertTo-Json ForEach-Object Get-CimInstance Get-Process Get-Service New-Object Test-Path Try-To Where-Object`)
	readingMethods  = strings.Fields(`Add CreateUpdateSearcher ExtendedProperty FromFileTimeUtc GetEnvironmentVariables
		GetSubKeyNames GetTotalHistoryCount GetValue GetValueNames Invoke InvokeGet Max Min NameSpace OpenBaseKey OpenSubKey QueryHistory
		Search Split ToInt64 Translate`)
	// The rest that could change something: another program, text run as code,
	// a file, a key opened for writing, and what Invoke may do to an account.
	writing = regexp.MustCompile(`(?i)\.exe\b|\.dll\b|\biex\b|(^|[\s;{(])&|(^|[^-])>|OpenSubKey\([^()]*,|\.Invoke\('(?:[^M]|M[^e])|\b(reg|net|netsh|sc|del|rm|mv|cp|ni|si|sp|rp|ri|start|kill)\s+[^=\s]`)

	commandName = regexp.MustCompile(`(?:^|[^\w$'\\-])([A-Za-z]+-[A-Za-z]+)\b`)
	methodName  = regexp.MustCompile(`(?:\.|::)([A-Za-z]\w*)\(`)
	comment     = regexp.MustCompile(`(?m)^\s*#.*$`)
)

func notReading(script string) (bad []string) {
	script = comment.ReplaceAllString(script, "")
	for _, m := range commandName.FindAllStringSubmatch(script, -1) {
		if !slices.Contains(readingCommands, m[1]) {
			bad = append(bad, m[1])
		}
	}
	for _, m := range methodName.FindAllStringSubmatch(script, -1) {
		if !slices.Contains(readingMethods, m[1]) {
			bad = append(bad, m[1]+"()")
		}
	}
	return append(bad, writing.FindAllString(script, -1)...)
}

func TestPowerShellScriptsOnlyRead(t *testing.T) {
	found := 0
	err := filepath.WalkDir("../../../examples/plugins", func(path string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".ps1" {
			return err
		}
		found++
		script, err := os.ReadFile(path)
		if bad := notReading(string(script)); len(bad) > 0 {
			t.Errorf("%s: %q", path, bad)
		}
		return err
	})
	if err != nil || found < 3 {
		t.Fatalf("%d scripts, %v", found, err)
	}
	for _, script := range []string{
		"Set-Service wuauserv", "$x | Remove-Item", "(Start-Process x)", "Install-WindowsFeature FS-SMB1", "New-Item x",
		"$key.SetValue('a', 1)", "$hklm.OpenSubKey($path, $true)", "$hklm.CreateSubKey('x')", "$installer.Install()",
		"netsh advfirewall reset", "& $program", "cmd.exe /c x", "'x' > C:\\file", "$group.Invoke('Add', $user)", "iex $text",
	} {
		if len(notReading(script)) == 0 {
			t.Errorf("not noticed: %s", script)
		}
	}
}
