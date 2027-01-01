// Package sshserve speaks the server's side of SSH on a stream that is already
// authenticated, so that ssh, scp, sftp, rsync, git and editors such as VS Code
// work through a connection of your own.
//
// # Security
//
// Serve asks for no key and no password. Whoever can write to the stream gets
// what Options.Allow lets them have: a shell, commands and files as the user that
// this process runs as, and the ports of this machine. The caller
// must have authenticated and encrypted the stream before it calls Serve. Never
// pass it a connection from a listener that others can reach.
//
// Serve makes a new host key for each connection. A client cannot check it, so
// the transport has to prove which machine this is (see package sshconfig).
//
// Serve runs everything as the user of this process. To run it as somebody else,
// start a process for the connection that becomes this user first.
//
// # Limits
//
// A connection has at most 128 shells, commands, transfers and forwarded
// connections at once. A client may set LANG, LC_*, COLORTERM and GIT_PROTOCOL,
// at most 100 variables for each session. ssh -R, -A and -X are refused.
package sshserve

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Options are what the caller decides. Only Allow is required.
type Options struct {
	// Allow is asked before anything starts or is connected to. An error refuses
	// it, and the client is told its text. nil is no answer: Serve then returns an
	// error and reads nothing. Use AllowAll to refuse nothing.
	//
	// It may be called for several requests at the same time. ctx ends with the
	// connection; Serve waits for Allow to return, so it has to return then. Nothing
	// starts on a yes that comes later.
	Allow func(ctx context.Context, r Request) (Watch, error)

	// Target says which targets of port forwarding (ssh -L, -D, -W) can be
	// reached; an error refuses one, and is also shown in the terminals of the
	// connection, as ssh keeps it to itself. It is asked before Allow, which cannot
	// allow what it refused. nil allows what Target.Local says: ports of localhost,
	// and no sockets. A socket can be worth more than a shell: that of Docker makes
	// whoever may write to it root.
	//
	// It sees the name that the client gave. That is resolved later, so a name
	// that somebody else controls can lead to any address.
	Target func(t Target) error

	// Env is the whole environment of what is started, beside TERM, SHELL (on
	// Unix) and what the client may set. nil is the environment of this process,
	// secrets in it included, with USER, LOGNAME and HOME of its user.
	Env []string
	// Home is where shells, commands and relative paths of SFTP begin. Empty: the
	// home of the user of this process. Serve does not change the working directory
	// of the process. On Windows, where that is another folder, SFTP takes a path
	// such as C:/x for a relative one; /C:/x works always.
	Home string
	// Shell is the path of the shell. Empty: on Unix SHELL of the environment,
	// unless that is nologin or false, else zsh (macOS), bash or sh; on Windows
	// PowerShell, else cmd.exe. It gets a command after -c, and PowerShell and
	// cmd.exe in their own ways.
	Shell string

	// Version is what the server calls itself, such as SSH-2.0-Example. Empty:
	// SSH-2.0-sshserve. Another begin, or more than printable ASCII, is an error.
	Version string
	// Name is put before messages for the person, as "Name: text". Empty: nothing.
	Name string
}

// Kind is what a client asks for.
type Kind int

const (
	// Shell is the shell of Options.Shell.
	Shell Kind = iota + 1
	// Command is a command line for that shell. Old scp and rsync are this too.
	Command
	// SFTP is the transfer and change of files, for scp, sftp and editors. Which
	// files is not asked.
	SFTP
	// Forward is one connection to a port or socket.
	Forward
)

// String is the kind in small letters, such as "command".
func (k Kind) String() string {
	if k < Shell || k > Forward {
		return "kind " + strconv.Itoa(int(k))
	}
	return [...]string{"shell", "command", "sftp", "forward"}[k-1]
}

// Request is what Options.Allow is asked about.
type Request struct {
	Kind Kind
	// Text is the path of the shell, the command line, or the target of a
	// forwarded connection. It is empty for SFTP.
	Text string
	// Target is that of Forward.
	Target Target
	// Terminal: the shell or command runs on a terminal, of this size.
	Terminal   bool
	Cols, Rows uint16
	// User is the one that the client named, as in ssh root@host. It is only a claim:
	// nobody has checked it, and the program runs as the user of this process in any
	// case. It may be empty, long or have any bytes, so make it safe before you show
	// or store it.
	User string
}

// Target is where a forwarded connection leads.
type Target struct {
	// Host and Port, as the client named them.
	Host string
	Port uint16
	// Socket is the path of a Unix socket. Host and Port are empty then.
	Socket string
}

// Local says whether the target is a port of this machine: of the name localhost
// or a loopback address. Other names are not, whatever they resolve to, and nor is
// a socket.
func (t Target) Local() bool {
	return t.Socket == "" && (t.Host == "localhost" || net.ParseIP(t.Host).IsLoopback())
}

// String is host:port or the path of the socket.
func (t Target) String() string {
	if t.Socket != "" {
		return t.Socket
	}
	return net.JoinHostPort(t.Host, strconv.Itoa(int(t.Port)))
}

// Watch is what the caller wants to know about something that it allowed. Each
// field may be nil or empty. All but Ended are only for what runs on a terminal.
//
// The functions of one Watch are called one after the other, and not after Ended.
// A slice is valid only during the call. What is slow here makes the terminal slow, and
// Serve waits for what does not return.
type Watch struct {
	// Notice is shown in the terminal before the program starts. Without a
	// terminal it is dropped.
	Notice string
	// Input gets what the person types, before the program does; passwords too.
	Input func(p []byte)
	// Output gets what the terminal shows, before the client does.
	Output func(p []byte)
	// Resize gets each new size of the terminal.
	Resize func(cols, rows uint16)
	// Ended is called once, also when it could not be started.
	Ended func(e End)
}

// End is how something ended.
type End struct {
	// Code is the exit code, or -1 if there is none.
	Code int
	// Signal ended the program, as SSH names it, such as TERM (Unix).
	Signal string
	// Err is why it did not start, why the connection was not made, or that it
	// could not be ended.
	Err error
}

// AllowAll is an Options.Allow that refuses nothing.
func AllowAll(context.Context, Request) (Watch, error) { return Watch{}, nil }

const (
	dialTimeout = 10 * time.Second
	// endGrace is how long what still runs has to end by itself once the
	// connection is over, and how long a killed program may take to go.
	endGrace = 2 * time.Second
	// maxChannels is how many shells, commands and connections one SSH
	// connection may have at once.
	maxChannels = 128
)

// Serve speaks SSH on conn until the client is gone, conn fails or ctx ends. It
// closes conn.
//
// Before it returns, it hangs up on every program that it started and kills those
// that are still there after two seconds, with their process group (Unix) or all
// that they started (Windows), and it has called every Ended. On Unix, a program
// stays that moved to a process group of its own, or that one left behind which
// ended before. What the system cannot end, such as an operation on a file
// server that is gone, is left after two more seconds, and its Ended says so.
//
// It returns nil when an SSH connection was there and has ended, the error of ctx
// when that ended it, and else why there was none. If a function of Options or
// Watch panics, what it was asked about does not start, the connection ends, and
// Serve returns an error with the panic.
//
// conn needs to allow a Read, a Write and a Close at the same time, and Close has
// to return. It need not wake a Read or Write: Serve returns all the same, but one
// goroutine for each stays until that call returns, and a Read can take bytes that
// nobody gets. Serve has no time limit for a client that says nothing: use ctx.
// It changes nothing of the process: not its working directory, its signals or its
// standard streams.
func Serve(ctx context.Context, conn io.ReadWriteCloser, o Options) error {
	s, err := newServer(o)
	if err != nil {
		return errors.Join(err, conn.Close())
	}
	defer s.release()
	s.stream = newStream(conn)
	defer func() { _ = s.stream.Close() }()
	defer context.AfterFunc(ctx, func() { _ = s.stream.Close() })()
	s.ctx, s.cancel = context.WithCancel(ctx)
	defer s.cancel()

	err = s.serve()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.fault != nil:
		return s.fault
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return err
}

// checkVersion refuses what the line of the version in SSH cannot have.
func checkVersion(v string) error {
	if !strings.HasPrefix(v, "SSH-2.0-") || len(v) == len("SSH-2.0-") || len(v) > 253 ||
		strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r > '~' }) {
		return errors.New("sshserve: Options.Version " + strconv.Quote(v) + " is not SSH-2.0- and printable ASCII, 253 letters at most")
	}
	return nil
}

// hostKey is one for this connection alone.
func hostKey() (ssh.Signer, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return ssh.NewSignerFromKey(key)
}
