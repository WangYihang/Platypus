package hostbackups

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	maxPath    = 1024
	maxStars   = 5
	hour       = 3600
	maxAgeDays = 366
	maxMinSize = 1 << 50
)

var unitName = regexp.MustCompile(`^[A-Za-z0-9:_.\\@-]{1,240}\.(service|timer)$`)

// Check returns c tidied up, or what is wrong with it, for the user. The name and
// the tag are not looked at.
func Check(c storage.BackupCheck) (*storage.BackupCheck, error) {
	c.Path, c.Unit = strings.TrimSpace(c.Path), strings.TrimSpace(c.Unit)
	var err error
	switch {
	case (c.Path == "") == (c.Unit == ""):
		return nil, errors.New("give either a path or a systemd unit")
	case c.Path != "":
		c.Path, err = checkPath(c.Path)
	default:
		c.Unit, err = checkUnit(c.Unit)
		// A run has no size.
		c.MinSize, c.AgeOnly = 0, false
	}
	switch {
	case err != nil:
		return nil, err
	case c.MaxAgeSec < hour || c.MaxAgeSec > maxAgeDays*24*hour:
		return nil, fmt.Errorf("the maximum age must be from 1 hour to %d days: backups are looked at every hour", maxAgeDays)
	case c.MinSize < 0 || c.MinSize > maxMinSize:
		return nil, errors.New("the minimum size must be from 0 bytes to 1 PiB")
	case c.AgeOnly && c.MinSize > 0:
		return nil, errors.New("a check of the age only has no minimum size")
	}
	return &c, nil
}

func checkPath(p string) (string, error) {
	switch {
	case strings.HasPrefix(p, "~") || strings.HasPrefix(p, "$"):
		return "", errors.New("write the home directory out, such as /root or /home/anna: ~ and variables are not known here")
	case !strings.HasPrefix(p, "/") || len(p) > maxPath || strings.ContainsAny(p, "\x00\n\r"):
		return "", fmt.Errorf("%q is not a path that begins with /", p)
	case slices.Contains(strings.Split(p, "/"), ".."):
		return "", errors.New(".. is not allowed in the path")
	case strings.Contains(p, "**"):
		return "", errors.New("** is not known: * stands for one part of the path, so write one for each directory")
	case strings.Count(p, "*") > maxStars:
		return "", fmt.Errorf("a path has at most %d *", maxStars)
	}
	if p = path.Clean(p); p == "/" {
		return "", errors.New("/ is no backup")
	}
	return p, nil
}

func checkUnit(unit string) (string, error) {
	if !strings.HasSuffix(unit, ".service") && !strings.HasSuffix(unit, ".timer") {
		unit += ".service"
	}
	if !unitName.MatchString(unit) {
		return "", fmt.Errorf("%q is not the name of a systemd service or timer", unit)
	}
	return unit, nil
}
