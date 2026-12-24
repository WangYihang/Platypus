package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A busy host: what one agent finds on a machine that many people and
// programs have used for years.
const (
	busyProcesses = 2000
	busyUsers     = 50
	busyRepos     = 100
	// busyFilesPerRepo makes 200,000 files in one home.
	busyFilesPerRepo = 2000
	busyLogMB        = 1024 // auth.log, auth.log.1 and syslog each
	busyLoginRecords = 1_000_000
	busyCommands     = 10_000 // in each user's history
	fileMode         = 0o644
	dirMode          = 0o755
)

// busyHost is where the files of the busy host are, made once.
type busyHost struct{ dir string }

func (b busyHost) path(p ...string) string { return filepath.Join(append([]string{b.dir}, p...)...) }

func (b busyHost) make() error {
	if _, err := os.Stat(b.path("done")); err == nil {
		return nil
	}
	say("making the files of a busy host, once")
	if err := os.RemoveAll(b.dir); err != nil {
		return err
	}
	for _, step := range []func() error{b.users, b.repos, b.logs, b.loginRecords} {
		if err := step(); err != nil {
			return err
		}
	}
	return write(b.path("done"), "")
}

func write(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), fileMode) //nolint:gosec // G306: files of a host, as it has them
}

func busyUser(n int) string { return fmt.Sprintf("user%02d", n) }

func (b busyHost) users() error {
	var passwd strings.Builder
	passwd.WriteString("root:x:0:0:root:/root:/bin/bash\nwww-data:x:33:33::/var/www:/usr/sbin/nologin\nsshd:x:100:65534::/run/sshd:/usr/sbin/nologin\n")
	for u := range busyUsers {
		name, id := busyUser(u), 1000+u
		fmt.Fprintf(&passwd, "%s:x:%d:%d::/home/%s:/bin/bash\n", name, id, id, name)
		var history, keys strings.Builder
		for i := range busyCommands {
			fmt.Fprintf(&history, "#%d\nkubectl -n team-%d get pods --selector app=service-%d -o wide\n", 1_700_000_000+i*600, u, i)
		}
		for i := range 20 {
			fmt.Fprintf(&keys, "%s %s@laptop-%d\n", sshKeyOf(name, i), name, i)
		}
		for file, text := range map[string]string{
			".bash_history": history.String(), ".ssh/authorized_keys": keys.String(),
			".profile": "export PATH=$HOME/bin:$PATH\nexport EDITOR=vim\n", ".aws/credentials": "[default]\naws_access_key_id = EXAMPLE\n",
			".gitconfig": "[user]\n\tname = " + name + "\n", ".docker/config.json": "{}\n",
		} {
			if err := write(b.path("home", name, file), text); err != nil {
				return err
			}
		}
	}
	return write(b.path("passwd"), passwd.String())
}

// repos fills the home of the first user: repositories with their
// sources, and what a package manager put beside them.
func (b busyHost) repos() error {
	for r := range busyRepos {
		repo := b.path("home", busyUser(0), "src", fmt.Sprintf("project-%03d", r))
		for file, text := range map[string]string{
			".git/HEAD": "ref: refs/heads/main\n", ".git/refs/heads/main": strings.Repeat("a", 40) + "\n",
			".git/config": fmt.Sprintf("[remote \"origin\"]\n\turl = https://git.example.com/team/project-%03d.git\n", r),
			".env":        "DATABASE_URL=postgres://localhost/app\nDEBUG=1\n", "package.json": "{}\n",
		} {
			if err := write(filepath.Join(repo, file), text); err != nil {
				return err
			}
		}
		for i := range busyFilesPerRepo {
			dir := fmt.Sprintf("node_modules/package-%d/lib", i/20)
			switch {
			case i%10 < 2:
				dir = fmt.Sprintf("src/part-%d/unit-%d", i%7, i%50)
			case i%10 == 2:
				dir = fmt.Sprintf(".git/objects/%02x", i%256)
			}
			if err := write(filepath.Join(repo, dir, fmt.Sprintf("file-%d.js", i)), "module.exports = 1\n"); err != nil {
				return err
			}
		}
	}
	return nil
}

// logs are of a host open to the internet: failed logins without end.
func (b busyHost) logs() error {
	now := time.Now()
	for name, line := range map[string]func(i int) string{
		"auth.log": func(i int) string {
			return fmt.Sprintf("sshd[%d]: Failed password for invalid user admin%d from 10.%d.%d.%d port %d ssh2", i%60000, i%5000, i%200, i%251, i%253, 1024+i%60000)
		},
		"syslog": func(i int) string {
			return fmt.Sprintf("app[%d]: request %d answered in %d ms, status 200, path /api/v1/items/%d", i%60000, i, i%900, i)
		},
	} {
		days := 7 // one file holds a week
		if err := logFile(b.path("log", name), now.AddDate(0, 0, -days), now, line); err != nil {
			return err
		}
		if err := logFile(b.path("log", name+".1"), now.AddDate(0, 0, -2*days), now.AddDate(0, 0, -days), line); err != nil {
			return err
		}
	}
	return nil
}

func logFile(path string, from, to time.Time, line func(i int) string) error {
	const lineBytes = 130 // about
	lines := busyLogMB << 20 / lineBytes
	return create(path, to, func(w *bufio.Writer) error {
		for i := range lines {
			at := from.Add(to.Sub(from) / time.Duration(lines) * time.Duration(i))
			if _, err := fmt.Fprintf(w, "%s busy %s\n", at.Format("2006-01-02T15:04:05.000000-07:00"), line(i)); err != nil {
				return err
			}
		}
		return nil
	})
}

// create writes a large file that was changed last at the time given.
func create(path string, changed time.Time, fill func(*bufio.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w := bufio.NewWriterSize(f, 1<<20)
	if err := fill(w); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return os.Chtimes(path, changed, changed)
}

// loginRecords writes btmp and wtmp, in the format of glibc's utmp.h.
func (b busyHost) loginRecords() error {
	type utmp struct {
		Type, _   int16
		PID       int32
		Line      [32]byte
		ID        [4]byte
		User      [32]byte
		Host      [256]byte
		_         [4]byte
		Session   int32
		Sec, Usec int32
		Addr      [4]uint32
		_         [20]byte
	}
	now := time.Now()
	for name, records := range map[string]int{"btmp": busyLoginRecords, "wtmp": busyLoginRecords / 10} {
		err := create(b.path("log", name), now, func(w *bufio.Writer) error {
			for i := range records {
				r := utmp{Type: 6, PID: int32(i % 60000), Sec: int32(now.Unix() - int64(records-i))} //nolint:gosec // G115: fits until 2038
				if name == "wtmp" {
					r.Type = 7
				}
				copy(r.Line[:], "ssh:notty")
				copy(r.User[:], busyUser(i%busyUsers))
				copy(r.Host[:], fmt.Sprintf("10.0.%d.%d", i/250%250, i%250))
				if err := binary.Write(w, binary.LittleEndian, &r); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// mounts puts the files where a host has them.
func (b busyHost) mounts() []string {
	return []string{"-v", b.path("passwd") + ":/etc/passwd:ro", "-v", b.path("home") + ":/home:ro", "-v", b.path("log") + ":/var/log:ro"}
}

// processes starts the programs of the host: many users, each with a
// large environment.
const processes = `
for i in $(seq 1 $PROCESSES); do
  u=$((1000 + i % 50))
  setpriv --reuid $u --clear-groups env HOME=/home/user$((i % 50)) SERVICE=service-$((i % 200)) INSTANCE=$i \
    $(for v in $(seq 1 40); do echo SETTING_$v=value-of-$v-for-service-$((i % 200)); done) sleep infinity &
done
echo started
wait`
