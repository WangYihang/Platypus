package cli

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

// askCode reads a code of the web UI for server. It is no flag: other users can
// see those.
func askCode(rc *runContext, server string) (string, error) {
	_, _ = fmt.Fprint(rc.errOut, printable("Code from the web UI of "+server+": "))
	line, err := readLine(rc, rc.in)
	if err != nil {
		return "", err
	}
	return codeFor(line, server)
}

// codeFor takes a code apart: the page puts its own address in front, as in
// platypus.example.com/CODE. A server that only looks like the user's could
// send them to the page of the real one and use the code there, so it gets
// none that names another address.
func codeFor(line, server string) (string, error) {
	if line == "" {
		return "", usagef("no code")
	}
	i := strings.LastIndex(line, "/")
	if i < 0 {
		return "", usagef("the code does not say which server it is for. Copy all of it; if there is no more, the server is older than this platypus-cli")
	}
	u, err := url.Parse(server)
	if err != nil {
		return "", err
	}
	if of := line[:i]; hostKey(of, u.Scheme) != hostKey(u.Host, u.Scheme) {
		// xn--…, as a letter of another alphabet can look like the right one.
		typed, err := idna.Punycode.ToASCII(u.Host)
		if err != nil {
			return "", err
		}
		return "", usagef("this code is for %s, but you are talking to %s, so it was not sent. If the first is the server that you want, use its address in the command; if you do not know why they differ, somebody may be after your access", of, typed)
	}
	if line[i+1:] == "" {
		return "", usagef("no code")
	}
	return line[i+1:], nil
}

// hostKey is one spelling for the host and port of an address, that of a
// browser.
func hostKey(hostPort, scheme string) string {
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil { // no port
		host, port = strings.Trim(hostPort, "[]"), ""
	}
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[scheme]
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	} else if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = ascii
	}
	return net.JoinHostPort(strings.ToLower(host), port)
}
