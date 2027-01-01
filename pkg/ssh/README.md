# ssh

Three Go packages to let people use their own `ssh`, `scp`, `sftp`, `rsync`, `git` and
editor through a connection that your program already has, such as a TLS connection
or a WebSocket. No port is opened and no keys are handed out.

| Package | What it does |
|---|---|
| [`sshserve`](sshserve/sshserve.go) | The server's side of SSH on a stream: shells, commands, files and port forwarding. You are asked before each of them, and can record terminals |
| [`sshconfig`](sshconfig/sshconfig.go) | Adds your hosts to `~/.ssh/config`, in a file of its own, so that `ssh web-01` runs your program |
| [`ptyproc`](ptyproc/pty.go) | Runs a program on a terminal: a pseudo-terminal on Unix, ConPTY on Windows |

```sh
go get github.com/WangYihang/Platypus/pkg/ssh
```

It needs Go 1.26, and runs on Linux, macOS, FreeBSD and Windows (terminals: Windows 10
1809, Server 2019 or newer). The versions are `v0`: a minor version can change the API,
and [Versions](#versions) says how.

## Security

**`sshserve.Serve` asks for no key and no password.** Whoever can write to the stream
gets a shell as the user of your process, if your `Allow` does not say no. So:

- Authenticate and encrypt the stream before you call `Serve`. Never give it a
  connection from a listener that others can reach.
- Answer in `Allow` who may do what. Without `Allow`, `Serve` refuses to work.
- Set `Env`. Without it, programs get the environment of your process, with the
  secrets in it.
- Forwarding reaches only ports of localhost, until you set `Target`. Think before you
  allow sockets there: that of Docker, for example, makes its user root.
- `Request.User`, as in `ssh root@web-01`, is only what the client says. Programs run as the
  user of your process in any case; refuse in `Allow` a name that promises another one.
- The host key is new for each connection, and `sshconfig` tells ssh not to check it.
  Your transport has to prove which machine this is.
- To run programs as another user, start a process as that user and call `Serve` in it.

Found a hole? See [SECURITY.md](../../SECURITY.md).

## Use

On the machine that is reached, with `conn` from your transport:

```go
err := sshserve.Serve(ctx, conn, sshserve.Options{
	Name: "Example",
	Env:  []string{"PATH=/usr/bin:/bin", "HOME=/home/deploy", "USER=deploy"},
	Home: "/home/deploy",
	Allow: func(ctx context.Context, r sshserve.Request) (sshserve.Watch, error) {
		if r.Kind == sshserve.Forward {
			return sshserve.Watch{}, errors.New("no port forwarding here")
		}
		log.Println("starts:", r.Kind, r.Text)
		return sshserve.Watch{
			Output: func(p []byte) { recording.Write(p) },
			Ended:  func(e sshserve.End) { log.Println("ended with", e.Code) },
		}, nil
	},
})
```

On the machine of the person, once:

```go
err := sshconfig.File{
	Name: "example_config",
	Head: "# Written by \"example setup\".\n",
}.Set(sshconfig.Section{
	Title:   "example.com",
	Hosts:   []string{"web-01", "web-02"},
	Program: "/usr/local/bin/example",
	Args:    []string{"connect"},
	Tokens:  []string{"%n"},
})
```

With `User` and `OtherUser` too, your program hears whether somebody gave ssh another user.

`ssh web-01` then runs `/usr/local/bin/example connect web-01`, which has to open the
stream to that machine and copy it to and from its standard input and output. Each
package has an example that runs: `go test -v -run Example ./...`

## On Windows

`go test ./...` in this folder has tests that only Windows runs: that the exit codes of
cmd.exe and PowerShell arrive, and that nothing is left of what a connection started.
What no test does; try it by hand after a change, with a program of yours or
`platypus-cli ssh`:

1. To a Windows machine: `ssh host`, then type, change the size of the window, press
   Ctrl+C in `ping -t localhost`, and run an editor that fills the screen.
2. `ssh host "cmd /c exit 3"`, then look at the exit code: 3.
3. Start `ping -t localhost` in `ssh host`, close the window of ssh, and look in the task
   manager of the host: `PING.EXE` is gone. The same with `ssh host ping -t localhost`.
4. `scp`, `sftp` and VS Code (Remote - SSH), also with a path such as `/C:/Windows/Temp`
   and a file name that is not in English.
5. From a Windows machine: a program in a folder with a space in its name, with the ssh of
   Windows and with that of Git for Windows.

Why words on Windows are quoted as they are, and which are refused, is in
[`section.go`](sshconfig/section.go).

## Versions

A version is a tag such as `pkg/ssh/v0.1.0`. It has nothing to do with the versions of
Platypus, in which these packages began and which uses them itself.

- `v0.1.0`: the first one.

## Licence

[Apache-2.0](LICENSE), for everything in this folder. The rest of the repository, beside
its clients in `sdk`, is under LGPL-3.0. The module imports nothing of it, which a test
checks.
