package agent

import (
	"encoding/binary"
	"strings"
)

// splitProcArgs takes apart what the sysctl kern.procargs2 of macOS returns:
// the number of arguments, the path of the program, zeros, the arguments and
// the environment, each with a zero at its end.
func splitProcArgs(raw []byte) (args, environ []string, ok bool) {
	if len(raw) < 4 {
		return nil, nil, false
	}
	n := int(binary.LittleEndian.Uint32(raw))
	_, rest, _ := strings.Cut(string(raw[4:]), "\x00")
	all := strings.Split(strings.TrimLeft(rest, "\x00"), "\x00")
	if n < 1 || n > len(all) {
		return nil, nil, false
	}
	return all[:n], all[n:], true
}
