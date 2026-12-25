package storage

import (
	"regexp"

	"github.com/WangYihang/Platypus/internal/sentence"
)

var (
	// throughHost and behindHost are the sentences indirect_through and
	// offline_behind of internal/alerts in English.
	throughHost = regexp.MustCompile(`(?s)^It is connected through .*\. Without a host that connects it, it goes offline\.$`)
	behindHost  = regexp.MustCompile(` ?Hosts that reached the server through it and are offline too: [0-9]+\.`)
)

func throughAnother() sentence.Text {
	return sentence.Of("indirect_through_another", "It is connected through another host. Without a host that connects it, it goes offline.")
}

// WithoutOtherHosts is the detail of an alert that does not say through which
// host its own is connected, or how many were behind it, for somebody who does
// not see all of them.
func WithoutOtherHosts(detail string, texts AlertTexts) (string, AlertTexts) {
	detail = behindHost.ReplaceAllString(detail, "")
	if throughHost.MatchString(detail) {
		detail = throughAnother().String()
	}
	var left sentence.Text
	for _, s := range texts.Detail {
		switch s.Code {
		case "offline_behind":
		case "indirect_through":
			left = left.And(throughAnother())
		default:
			left = append(left, s)
		}
	}
	texts.Detail = left
	return detail, texts
}

// HideOtherHosts makes a what somebody with reach may read (WithoutOtherHosts).
func (a *Alert) HideOtherHosts(reach HostReach) {
	if reach.LimitIn(a.ProjectID) != nil {
		a.Detail, a.Texts = WithoutOtherHosts(a.Detail, a.Texts)
	}
}
