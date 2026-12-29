package alerts

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/secondfactor"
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
		if e := &m.events[i]; e.Account != nil {
			e.Account, e.Actor.Name = cleanAccount(*e.Account, settings), oneLine(e.Actor.Name, maxField)
		}
	}
	if m.count() == 1 && len(m.events) == 1 && m.events[0].Account != nil {
		m.account = m.accountWords(m.events[0])
	}
}

// maxField is how much of a name a JSON message has.
const maxField = 500

// cleanAccount is a without what the channel is not to tell. Its names are one
// line, as a user or a token from an older server may have any character.
func cleanAccount(a storage.EventAccount, settings storage.ChannelSettings) *storage.EventAccount {
	for _, name := range []*string{&a.User, &a.Role, &a.TokenName, &a.Channel} {
		*name = oneLine(*name, maxField)
	}
	a.Users = slices.Clone(a.Users)
	for i, name := range a.Users {
		a.Users[i] = oneLine(name, maxField)
	}
	if a.Network != nil && settings[SettingAddresses] == "" {
		network := *a.Network
		network.Address = ""
		a.Network = &network
	}
	return &a
}

// name is a name as the message shows it. In a message for people no app makes a
// link or a mention of it: somebody may have chosen it for that.
func (m message) name(s string) string {
	if s = value(s); m.forPrograms {
		return s
	}
	return unlinked(s)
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
	return e.Event == storage.EventNewAdmin || e.Event == storage.EventMessagesOff || e.Account != nil && e.Account.RightPassword
}

func (m message) urgentAccount() bool { return slices.ContainsFunc(m.events, urgentAccount) }

func (m message) activityURL() string {
	return strings.TrimSuffix(m.root, "/projects") + "/admin/activity"
}

func (m message) entryURL(a *storage.EventAccount) string {
	if a.ActivityID == 0 {
		return m.activityURL()
	}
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
	case storage.EventMessagesOff:
		m.messagesOff(out, e)
	}
	return out
}

func (m message) newAdmin(out *accountMessage, e storage.ChannelEvent) {
	l, a, by := m.language, e.Account, m.actorName(e)
	who, role := m.name(a.User), m.name(a.Role)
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
		names[i] = m.name(name)
	}
	list := strings.Join(names, betweens.In(m.language))
	if more := a.Count - len(names); more > 0 {
		list = andOthers.In(m.language, list, more)
	}
	return haveRole.in(m.language, a.Count, list)
}

func (m message) protectionRemoved(out *accountMessage, e storage.ChannelEvent) {
	l, a, who, by := m.language, e.Account, m.name(e.Account.User), m.actorName(e)
	out.line, out.toDo = m.byWhom(e), resetUnlessAsked.In(l, who)
	var means []string
	switch {
	case a.RequiredOf != "":
		out.title, out.toDo = requirementLess[a.RequiredOf].In(l), checkRequirement.In(l, by)
		means = []string{mayTurnOff.In(l)}
		if a.RequiredOf == secondfactor.RequireNobody {
			means = []string{allMayTurnOff.In(l)}
		}
	case slices.Contains(a.Removed, storage.RemovedPassword):
		out.title = newPassword.In(l, who)
		if by != "" {
			out.toDo = changedUnasked.In(l, who, by)
		}
		if slices.Contains(a.Removed, storage.RemovedPasskeys) {
			means = []string{passkeysGoneToo.In(l)}
		}
	case slices.Contains(a.Removed, storage.RemovedPasskeys):
		out.title = passkeysGone.In(l, who)
	default:
		out.title = factorGone.In(l, who)
	}
	if a.PasswordAlone {
		means = append(means, passwordAlone.In(l, who))
	}
	out.means = strings.Join(means, between(l))
}

// protectionLabel is what kind of protection is gone, for a line among others.
func (m message) protectionLabel(a *storage.EventAccount, label string) string {
	switch {
	case a.RequiredOf != "":
		return requirementShort.In(m.language)
	case slices.Contains(a.Removed, storage.RemovedPassword):
		return newPasswordShort.In(m.language)
	case slices.Contains(a.Removed, storage.RemovedPasskeys):
		return passkeysGoneShort.In(m.language)
	}
	return label
}

func (m message) wideToken(out *accountMessage, e storage.ChannelEvent) {
	l, a, who := m.language, e.Account, m.name(e.Account.User)
	title := tokenMade
	switch {
	case a.NewSecret:
		title = tokenSecret
	case a.Changed:
		title = tokenWidened
	}
	out.title = title.In(l, who)
	out.line = tokenUntil.In(l, m.name(a.TokenName), a.TokenEnds) + dot + m.today(e)
	var can []string
	for _, right := range []string{storage.CanManage, storage.CanExec, storage.CanChange, storage.CanSecret} {
		if slices.Contains(a.Can, right) {
			if n := a.InProjects[right]; n > 0 {
				can = append(can, tokenCanIn[right].In(l, n))
				continue
			}
			can = append(can, tokenCan[right].In(l))
		}
	}
	out.means, out.toDo = strings.Join(can, between(l)), resetUnlessThem.In(l, who)
}

func (m message) newNetwork(out *accountMessage, e storage.ChannelEvent) {
	l, a, who := m.language, e.Account, m.name(e.Account.User)
	out.title, out.line = newNetworkOf.In(l, who), strings.TrimPrefix(m.networkName(a.Network)+dot+m.today(e), dot)
	out.means, out.toDo = notSeenFor.in(l, a.Days, who), resetUnlessThem.In(l, who)
	if by, ok := signedInWith[a.Method]; ok {
		out.means += between(l) + signedInBy.In(l, by.In(l))
	}
}

func (m message) failedSignIns(out *accountMessage, e storage.ChannelEvent) {
	l, a, who := m.language, e.Account, m.name(e.Account.User)
	out.line = lastAt.In(l, m.today(e))
	if from := m.networkName(a.Network); from != "" {
		out.line = lastFrom.In(l, from) + dot + m.today(e)
	}
	switch {
	case a.NoCode:
		out.title, out.means, out.toDo = passwordKnown.In(l, who), noCodes.In(l, a.Failures), askThem.In(l, who)
	case a.RightPassword:
		out.title, out.means, out.toDo = passwordKnown.In(l, who), wrongCodes.In(l, a.Failures), askThem.In(l, who)
	default:
		out.title, out.means, out.toDo = manyFailed.In(l, a.Failures, who), wrongPasswords.In(l), protectAccount.In(l, who)
	}
	if a.LastToday {
		out.toDo += between(l) + noMoreToday.In(l)
	}
}

func (m message) messagesOff(out *accountMessage, e storage.ChannelEvent) {
	l, a, by := m.language, e.Account, m.actorName(e)
	out.title, out.line = messagesOffBy[a.Change].In(l, by, m.name(a.Channel)), m.byWhom(e)
	out.means, out.toDo = lastMessage.In(l), checkChannels.In(l, by)
	switch a.Change {
	case storage.ChannelTellsLess:
		out.means = noLongerTold.In(l, strings.Join(m.labels(a.Removed), betweens.In(l)))
	case storage.ChannelNewAddress:
		out.means = lastMessageHere.In(l)
	}
}

func (m message) labels(events []string) []string {
	out := make([]string, len(events))
	for i, event := range events {
		out[i] = eventWords[event].label.In(m.language)
	}
	return out
}

// networkName is such as "Zhejiang, China Telecom", or "" when nothing is known
// that the channel may tell.
func (m message) networkName(n *storage.EventNetwork) string {
	if n == nil {
		return ""
	}
	parts := []string{m.name(cmp.Or(n.Province, n.Country)), m.name(n.Provider), m.name(n.Address)}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), comma.In(m.language))
}

// actorName is who did it, "" for a command on the server.
func (m message) actorName(e storage.ChannelEvent) string {
	if e.Actor.Type != "user" {
		return ""
	}
	return m.name(cmp.Or(e.Actor.Name, e.Actor.ID))
}

func (m message) byWhom(e storage.ChannelEvent) string {
	if by := m.actorName(e); by != "" {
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
	l, a, by := m.language, e.Account, m.actorName(e)
	label = eventWords[e.Event].label.In(l)
	about = []string{m.name(a.User)}
	switch e.Event {
	case storage.EventNewAdmin:
		if a.User == "" {
			about = []string{roleShort.In(l, m.name(a.Role)), usersHave.in(l, a.Count)}
		}
		if by == "" {
			about = append(about, commandShort.In(l))
		}
	case storage.EventProtectionRemoved:
		label = m.protectionLabel(a, label)
		if by == "" {
			about = append(about, commandShort.In(l))
		}
	case storage.EventWideToken:
		return label, []string{tokenOf.In(l, m.name(a.TokenName), m.name(a.User))}
	case storage.EventMessagesOff:
		return messagesOffShort.In(l), []string{messagesOffBy[a.Change].In(l, by, m.name(a.Channel))}
	case storage.EventNewNetwork:
		return label, append(about, m.networkName(a.Network))
	case storage.EventFailedSignIns:
		if a.NoCode {
			return label, append(about, noCodeShort.In(l), m.networkName(a.Network))
		}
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
