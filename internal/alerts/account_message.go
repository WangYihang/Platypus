package alerts

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Messages about accounts and rights (docs/design/account-messages.md). One that
// tells of a single event says what it means and what to do.

// accountMessage is that one, in words but without any markup.
type accountMessage struct {
	title string
	line  string // who did it or from where, and when
	means string
	toDo  string
	href  string
	// urgent: somebody else may be in already.
	urgent bool
}

// aboutAccount prepares m if it is about one such event and nothing else, and
// takes out what the channel is not to tell.
func (m *message) aboutAccount(settings storage.ChannelSettings) {
	m.events = slices.Clone(m.events)
	for i := range m.events {
		if a := m.events[i].Account; a != nil && a.Network != nil && settings[SettingAddresses] == "" {
			account, network := *a, *a.Network
			network.Address = ""
			account.Network, m.events[i].Account = &network, &account
		}
	}
	if m.count() == 1 && len(m.events) == 1 && m.events[0].Account != nil {
		m.account = m.accountWords(m.events[0])
	}
}

// accounts counts such events.
func (m message) accounts() int {
	n := 0
	for _, e := range m.events {
		if e.Account != nil {
			n++
		}
	}
	return n
}

// onlyAccounts: m tells of such events and nothing else.
func (m message) onlyAccounts() bool { return m.accounts() > 0 && m.accounts() == m.count() }

func urgentAccount(e storage.ChannelEvent) bool {
	return e.Event == storage.EventNewAdmin || e.Account != nil && e.Account.RightPassword
}

func (m message) urgentAccount() bool { return slices.ContainsFunc(m.events, urgentAccount) }

func (m message) activityURL() string {
	return strings.TrimSuffix(m.root, "/projects") + "/admin/activity"
}

func (m message) entryURL(a *storage.EventAccount) string {
	return m.activityURL() + "?entry=" + strconv.FormatInt(a.ActivityID, 10)
}

func (m message) accountWords(e storage.ChannelEvent) *accountMessage {
	out := &accountMessage{href: m.entryURL(e.Account), urgent: urgentAccount(e)}
	switch e.Event {
	case storage.EventNewAdmin:
		m.newAdmin(out, e)
	case storage.EventProtectionRemoved:
		m.protectionRemoved(out, e)
	case storage.EventWideToken:
		m.wideToken(out, e)
	case storage.EventNewNetwork:
		m.newNetwork(out, e)
	case storage.EventFailedSignIns:
		m.failedSignIns(out, e)
	}
	return out
}

func (m message) newAdmin(out *accountMessage, e storage.ChannelEvent) {
	l, a, by := m.language, e.Account, actorName(e)
	who, role := value(a.User), value(a.Role)
	out.line = m.byWhom(e)
	out.title, out.means, out.toDo = nowAdmin.In(l, who), managesAll.In(l, who), takeRoleAwayBy.In(l, by)
	switch {
	case who == "": // the command on the server changes no role
		out.title, out.means, out.toDo = roleManages.In(l, role), m.usersOfRole(a), changeRoleBackBy.In(l, by)
	case role != "":
		out.means = hasRole.In(l, who, role)
	}
	if by == "" {
		out.toDo = takeRoleAway.In(l)
	}
}

func (m message) usersOfRole(a *storage.EventAccount) string {
	names := make([]string, len(a.Users))
	for i, name := range a.Users {
		names[i] = value(name)
	}
	list := strings.Join(names, betweens.In(m.language))
	if more := a.Count - len(names); more > 0 {
		list = andOthers.In(m.language, list, more)
	}
	return haveRole.in(m.language, a.Count, list)
}

func (m message) protectionRemoved(out *accountMessage, e storage.ChannelEvent) {
	l, who := m.language, value(e.Account.User)
	title := factorGone
	if slices.Contains(e.Account.Removed, storage.RemovedPasskeys) {
		title = passkeysGone
	}
	out.title, out.line, out.toDo = title.In(l, who), m.byWhom(e), resetUnlessAsked.In(l, who)
	if e.Account.PasswordAlone {
		out.means = passwordAlone.In(l, who)
	}
}

func (m message) wideToken(out *accountMessage, e storage.ChannelEvent) {
	l, a, who := m.language, e.Account, value(e.Account.User)
	title := tokenMade
	if a.Changed {
		title = tokenWidened
	}
	out.title = title.In(l, who)
	out.line = tokenUntil.In(l, value(a.TokenName), a.TokenEnds) + dot + m.today(e)
	var can []string
	if slices.Contains(a.Can, storage.CanManage) {
		can = append(can, tokenManages.In(l))
	}
	if slices.Contains(a.Can, storage.CanExec) {
		can = append(can, tokenExecutes.In(l))
	}
	out.means, out.toDo = strings.Join(can, between(l)), resetUnlessThem.In(l, who)
}

func (m message) newNetwork(out *accountMessage, e storage.ChannelEvent) {
	l, a, who := m.language, e.Account, value(e.Account.User)
	out.title, out.line = newNetworkOf.In(l, who), strings.TrimPrefix(m.networkName(a.Network)+dot+m.today(e), dot)
	out.means, out.toDo = notSeenFor.in(l, a.Days, who), resetUnlessThem.In(l, who)
	if by, ok := signedInWith[a.Method]; ok {
		out.means += between(l) + signedInBy.In(l, by.In(l))
	}
}

func (m message) failedSignIns(out *accountMessage, e storage.ChannelEvent) {
	l, a, who := m.language, e.Account, value(e.Account.User)
	out.line = lastAt.In(l, m.today(e))
	if from := m.networkName(a.Network); from != "" {
		out.line = lastFrom.In(l, from) + dot + m.today(e)
	}
	if a.RightPassword {
		out.title, out.means, out.toDo = passwordKnown.In(l, who), wrongCodes.In(l, a.Failures), askThem.In(l, who)
	} else {
		out.title, out.means, out.toDo = manyFailed.In(l, a.Failures, who), wrongPasswords.In(l), protectAccount.In(l, who)
	}
	if a.LastToday {
		out.toDo += between(l) + noMoreToday.In(l)
	}
}

// networkName is such as "Zhejiang, China Telecom", or "" when nothing is known
// that the channel may tell.
func (m message) networkName(n *storage.EventNetwork) string {
	if n == nil {
		return ""
	}
	parts := []string{value(cmp.Or(n.Province, n.Country)), value(n.Provider), value(n.Address)}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), comma.In(m.language))
}

// actorName is who did it, "" for a command on the server.
func actorName(e storage.ChannelEvent) string {
	if e.Actor.Type != "user" {
		return ""
	}
	return value(cmp.Or(e.Actor.Name, e.Actor.ID))
}

func (m message) byWhom(e storage.ChannelEvent) string {
	if by := actorName(e); by != "" {
		return doneBy.In(m.language, by, m.today(e))
	}
	return doneByCommand.In(m.language, m.today(e))
}

// today is such as "today 14:30 (UTC+8)".
func (m message) today(e storage.ChannelEvent) string {
	c, at := m.newClock(), time.UnixMilli(e.At)
	if at.In(c.zone).Format(time.DateOnly) != m.now.In(c.zone).Format(time.DateOnly) {
		return c.at(at)
	}
	return todayAt.In(m.language, c.at(at))
}

// between is what stands between two sentences.
func between(l translate.Language) string {
	if l == translate.Chinese {
		return ""
	}
	return " "
}

func (a *accountMessage) lines() []string {
	return slices.DeleteFunc([]string{a.line, a.means, a.toDo}, func(s string) bool { return s == "" })
}

func (a *accountMessage) feishu(label string) notify.FeishuCard {
	card := notify.FeishuCard{Title: a.title, Colour: "orange", Sections: a.lines(), Plain: true, Buttons: []notify.FeishuLink{{Text: label, URL: a.href}}}
	if a.urgent {
		card.Colour = "red"
	}
	return card
}

// accountLine is what a line of a message about several says of e, without its
// time.
func (m message) accountLine(e storage.ChannelEvent) (label string, about []string) {
	l, a, by := m.language, e.Account, actorName(e)
	label = eventWords[e.Event].label.In(l)
	about = []string{value(a.User)}
	switch e.Event {
	case storage.EventNewAdmin:
		if a.User == "" {
			about = []string{roleShort.In(l, value(a.Role)), usersHave.in(l, a.Count)}
		}
		if by == "" {
			about = append(about, commandShort.In(l))
		}
	case storage.EventProtectionRemoved:
		if slices.Contains(a.Removed, storage.RemovedPasskeys) {
			label = passkeysGoneShort.In(l)
		}
		if by == "" {
			about = append(about, commandShort.In(l))
		}
	case storage.EventWideToken:
		return label, []string{tokenOf.In(l, value(a.TokenName), value(a.User))}
	case storage.EventNewNetwork:
		return label, append(about, m.networkName(a.Network))
	case storage.EventFailedSignIns:
		if a.RightPassword {
			return label, append(about, rightPasswordShort.In(l), m.networkName(a.Network))
		}
		return label, append(about, failedShort.In(l, a.Failures), m.networkName(a.Network))
	}
	if by != "" {
		about = append(about, byUser.In(l, by))
	}
	return label, about
}
