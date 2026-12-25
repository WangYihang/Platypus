package operations

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// asDropped is f for an upload that was dropped on a terminal or a desktop: as
// the user that it began with, if the role of the caller still allows that.
func (f *HostFiles) asDropped(d *storage.Dropped) (*HostFiles, error) {
	if d.Origin == "" {
		return f, nil
	}
	name := d.HostUser
	if d.HostUserKind == storage.HostUserAgent {
		name = ""
	}
	as, err := f.as.AsPlace(name, d.HostUserKind == storage.HostUserSignedIn)
	if err != nil {
		return nil, fromAuthz(err)
	}
	out := *f
	out.as = as
	return &out, nil
}

// startAgain fills req in from the upload req.Again of the same user to the
// same host, which has ended.
func (m *FileUploads) startAgain(ctx context.Context, host *storage.Host, userID string, req *UploadStart) error {
	if req.Again == "" {
		return nil
	}
	ft, _, err := m.load(ctx, host, userID, req.Again)
	if err != nil {
		return err
	}
	req.Path, req.Dropped = transferPath(ft), ft.Dropped
	return nil
}

const (
	maxDropDepth = 64
	maxNameBytes = 255
)

// PathInFolder is the path of the file name, which may be in folders of its own,
// below folder on a host with this OS. The parts of name come from the computer
// of somebody else and have to be plain names.
func PathInFolder(os, folder, name string) (string, error) {
	sep := "/"
	if os == "windows" {
		sep = `\`
	}
	parts := strings.Split(name, "/")
	if folder == "" || len(parts) > maxDropDepth {
		return "", Errorf(apierror.CodeInvalidArgument, "a folder on the host is required, and at most %d folders in it", maxDropDepth)
	}
	for _, part := range parts {
		if why := badName(os, part); why != "" {
			return "", Errorf(apierror.CodeInvalidArgument, "%q is no name for a file on this host: %s", part, why)
		}
	}
	return strings.TrimRight(folder, sep) + sep + strings.Join(parts, sep), nil
}

func badName(os, name string) string {
	switch {
	case name == "" || name == "." || name == "..":
		return "it names a folder"
	case len(name) > maxNameBytes:
		return "it is too long"
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return "it has a line break or another control character"
	case os == "windows" && strings.ContainsAny(name, `\/:*?"<>|`):
		return `Windows allows none of \ / : * ? " < > |`
	case os == "windows" && strings.TrimRight(name, ". ") != name:
		return "Windows allows no dot or space at the end"
	case os == "windows" && reservedOnWindows(name):
		return "Windows keeps it for a device"
	}
	return ""
}

// reservedOnWindows says that name is a device, as "nul" and "COM1.txt" are.
func reservedOnWindows(name string) bool {
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	port, isCOM := strings.CutPrefix(stem, "COM")
	if !isCOM {
		var isLPT bool
		if port, isLPT = strings.CutPrefix(stem, "LPT"); !isLPT {
			return false
		}
	}
	return utf8.RuneCountInString(port) == 1 && strings.ContainsAny(port, "123456789¹²³")
}
