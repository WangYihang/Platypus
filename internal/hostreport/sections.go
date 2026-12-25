package hostreport

import (
	"maps"
	"slices"
	"strconv"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What each section has.

func (w writer) data(section string) []block {
	r := w.r
	switch section {
	case "findings":
		return w.findings(r.Findings)
	case "alerts":
		return w.alerts(r.Alerts)
	case "config":
		return w.config(r.Config)
	case "ssh":
		return w.ssh(r.SSH)
	case "logins":
		return w.logins(r.Logins)
	case "autostart":
		return w.autostart(r.Autostart)
	case "containers":
		return w.containers(r.Containers)
	case "environment":
		return w.environment(r.Environment)
	case "history":
		return w.history(r.History)
	case "processes":
		return w.processes(r.Processes)
	case "listeners":
		return w.items(r.Listeners)
	case "services":
		return w.items(r.Services)
	case "packages":
		return w.items(r.Packages)
	}
	return nil
}

func col(name string, share float64) column { return column{Name: name, Share: share} }

func numbers(name string, share float64) column {
	return column{Name: name, Share: share, Number: true}
}

// withCommand adds the column of commands when the report has them.
func (w writer) withCommand(at int, cols ...column) []column {
	if w.r.Commands {
		cols = slices.Insert(cols, at, col(w.t("Command"), 5))
	}
	return cols
}

// about says that a list is cut or empty.
func about[T any](w writer, l operations.ReportList[T]) []block {
	var out []block
	if l.Cut() {
		out = append(out, para(line{
			{Text: w.t("%s of %s shown", number(len(l.Items)), number(l.Total)), Style: strong}, {Text: w.t(", %s.", w.t(l.Order))},
		}))
	}
	if len(l.Items) == 0 {
		out = append(out, softPara(w.t("None.")))
	}
	return out
}

// listed is a list and what there is to say about it.
func listed[T any](w writer, l operations.ReportList[T], kind block, row func(T) []cell) []block {
	out := about(w, l)
	if len(l.Items) == 0 {
		return out
	}
	if kind.Kind == list {
		for _, item := range l.Items {
			kind.Items = append(kind.Items, row(item)[0].Lines[0])
		}
	} else {
		kind.Rows = rowsOf(l.Items, row)
	}
	return append(out, kind)
}

func tabled(cols ...column) block { return block{Kind: table, Columns: cols} }

// severity is a word in the colour of a known one.
func (w writer) severity(s string) span {
	st := style("sev info")
	switch s {
	case "critical", "high", "medium", "low":
		st = style("sev " + s)
	}
	return span{Text: w.word("severity", s), Style: st}
}

func (w writer) findings(f *operations.ReportFindings) []block {
	c := f.Counts
	out := []block{para(text(w.t("%d critical, %d high, %d medium, %d low, %d info.", c.Critical, c.High, c.Medium, c.Low, c.Info)))}
	out = append(out, about(w, f.ReportList)...)
	for i := range f.Items {
		it := &f.Items[i]
		t := w.findingText(it)
		b := []block{{Kind: heading, Line: line{w.severity(it.Severity), {Text: " " + t.title + " "}, {Text: it.CheckID, Style: softCode}}}}
		if t.description != "" {
			b = append(b, para(text(t.description)))
		}
		if it.Evidence != "" {
			b = append(b, block{Kind: preformatted, Line: styled(w.evidence(it), code)})
		}
		if t.remediation != "" {
			b = append(b, para(line{{Text: w.t("Fix: "), Style: strong}, {Text: t.remediation}}))
		}
		out = append(out, block{Kind: finding, Blocks: b})
	}
	return out
}

func (w writer) alertTitle(a *operations.AlertView) string {
	if a.Texts == nil {
		return a.Title
	}
	return w.sentences(a.Title, a.Texts.Title)
}

func (w writer) alerts(l *operations.ReportList[operations.AlertView]) []block {
	return listed(w, *l, tabled(
		col(w.t("Severity"), 1.1), col(w.t("Alert"), 4), col(w.t("State"), 1.6), numbers(w.t("Times"), .8), col(w.t("Opened"), 1.4), col(w.t("Last seen"), 1.4),
	), func(a operations.AlertView) []cell {
		texts := a.Texts
		if texts == nil {
			texts = &storage.AlertTexts{}
		}
		what := txt(w.alertTitle(&a))
		what.add(w.sentences(a.Detail, texts.Detail), soft)
		state := w.word("alert_state", a.State)
		if a.AcknowledgedByName != "" {
			state = w.t("%s by %s", state, a.AcknowledgedByName)
		}
		return []cell{one(w.severity(a.Severity)), what, txt(state), txt(number(a.Count)), txt(millis(a.OpenedAtMs)), txt(millis(a.LastSeenAtMs))}
	})
}

// problem is one of the configuration files with all places that have it: a
// secret in the environment is in each process that got it.
type problem struct {
	risk, category, title, remediation string
	places                             []line
}

func (w writer) problems(leaks []operations.ReportLeak) []*problem {
	var out []*problem
	for i := range leaks {
		k := &leaks[i]
		t := w.leakText(k)
		at := slices.IndexFunc(out, func(p *problem) bool {
			return p.risk == k.Risk && p.category == k.Category && p.title == t.title && p.remediation == t.remediation
		})
		if at < 0 {
			at = len(out)
			out = append(out, &problem{risk: k.Risk, category: k.Category, title: t.title, remediation: t.remediation})
		}
		out[at].places = append(out[at].places, styled(k.Location, code))
	}
	return out
}

func (w writer) config(l *operations.ReportList[operations.ReportLeak]) []block {
	out := append([]block{softPara(w.t("Where they are. The secrets themselves are not in this report."))}, about(w, *l)...)
	for _, p := range w.problems(l.Items) {
		out = append(out, block{Kind: finding, Blocks: []block{
			{Kind: heading, Line: line{w.severity(p.risk), {Text: " " + p.title + " "}, {Text: p.category, Style: softCode}}},
			para(line{{Text: w.t("Fix: "), Style: strong}, {Text: p.remediation}}),
			{Kind: list, Items: p.places},
		}})
	}
	return out
}

func (w writer) ssh(s *operations.ReportSSH) []block {
	var out []block
	if s.Version != "" {
		out = append(out, para(text(s.Version)))
	}
	out = append(out, title(w.t("Accounts that can log in or have keys")))
	out = append(out, listed(w, s.Accounts, tabled(
		col(w.t("User"), 2), numbers("UID", 1), col(w.t("Shell"), 2), numbers(w.t("Authorized keys"), 1.3), numbers(w.t("Private keys"), 1.3),
	), func(a operations.ReportSSHAccount) []cell {
		uid := ""
		if a.UID != nil {
			uid = strconv.FormatUint(uint64(*a.UID), 10)
		}
		return []cell{txt(a.User), txt(uid), mono(a.Shell), txt(number(a.AuthorizedKeys)), txt(number(a.PrivateKeys))}
	})...)
	out = append(out, title(w.t("Keys")))
	out = append(out, listed(w, s.Keys, tabled(
		col(w.t("For"), 1.2), col(w.t("Key"), 4), col(w.t("Comment"), 1.8), col(w.t("Options"), 2), col(w.t("Last login here"), 1.4),
	), w.sshKey)...)
	out = append(out, title(w.t("sshd settings in effect")))
	if s.Derived {
		out = append(out, softPara(w.t("Worked out from the configuration files.")))
	}
	return append(out, listed(w, s.Settings, tabled(col(w.t("Setting"), 2), col(w.t("Value"), 4), col(w.t("For root, if different"), 2)),
		func(set operations.ReportSSHSetting) []cell {
			return []cell{mono(set.Keyword), mono(set.Value), mono(set.Root)}
		})...)
}

func (w writer) sshKey(k operations.SSHKeyView) []cell {
	owner, last := k.User, ""
	if k.Kind == "host" {
		owner = w.t("the host itself")
	}
	if k.LastLogin != nil {
		last = micros(k.LastLogin.HostUs)
	}
	key := k.KeyType
	if k.Bits != 0 {
		key += " " + strconv.FormatInt(k.Bits, 10)
	}
	what := txt(key)
	what.add(k.Fingerprint, code)
	what.add(withLine(k.Path, k.Line), softCode)
	options := cell{}
	for _, o := range k.Options {
		option := o.Name
		if o.Value != nil {
			option += "=" + *o.Value
		}
		options.add(option, code)
	}
	return []cell{txt(owner), what, txt(k.Comment), options, txt(last)}
}

func (w writer) logins(s *operations.AuthEventsSummary) []block {
	since := w.t("Since %s.", formatTime(s.SinceUnix)) + w.t(" ")
	if from := s.Coverage.CompleteFromUnix; from != nil {
		since += w.t("The logs were read in full from %s on.", formatTime(*from)) + w.t(" ")
	}
	since += w.t("Names that may be passwords are not in this report.")
	if s.HiddenNameFailures != 0 {
		since += w.t(" ") + w.t("%s failed logins had one.", number(s.HiddenNameFailures))
	}
	out := []block{para(text(since))}
	if len(s.Counts) == 0 {
		out = append(out, softPara(w.t("No events.")))
	} else {
		out = append(out, block{Kind: table, Columns: []column{col(w.t("Event"), 3), numbers(w.t("Times"), 1), col("", 4)},
			Rows: rowsOf(slices.Sorted(maps.Keys(s.Counts)), func(kind string) []cell {
				return []cell{txt(w.word("login", kind)), txt(number(s.Counts[kind])), {}}
			})})
	}
	if s.SessionsAtUnix == 0 {
		out = append(out, title(w.t("Logged in")))
	} else {
		out = append(out, title(w.t("Logged in on %s", formatTime(s.SessionsAtUnix))))
	}
	if len(s.Sessions) == 0 && s.SessionsAtUnix == 0 {
		out = append(out, softPara(w.t("Not known.")))
	} else {
		out = append(out, w.sessions(s.Sessions))
	}
	if s.SessionsTruncated {
		out = append(out, para(text(w.t("There were more."))))
	}
	out = append(out, title(w.t("Last login of each user")), w.sessions(s.LastLogins))
	if s.LastLoginsTruncated {
		out = append(out, para(text(w.t("Only %d users are shown, the last to log in first.", len(s.LastLogins)))))
	}
	return append(out,
		title(w.t("Addresses with the most failed logins")), w.tally(s.TopFailedRemotes),
		title(w.t("Names with the most failed logins")), w.tally(s.TopFailedUsers))
}

func (w writer) sessions(logins []operations.AuthLogin) block {
	if len(logins) == 0 {
		return softPara(w.t("None."))
	}
	return block{Kind: table, Columns: []column{col(w.t("User"), 2), col(w.t("When"), 1.5), col(w.t("From"), 2.5), col(w.t("Terminal"), 1)},
		Rows: rowsOf(logins, func(s operations.AuthLogin) []cell {
			from := s.RemoteIP
			if from == "" {
				from = s.RemoteHost
			}
			return []cell{txt(s.User), txt(micros(s.TsUs)), txt(from), txt(s.TTY)}
		})}
}

func (w writer) tally(top []operations.AuthTally) block {
	if len(top) == 0 {
		return softPara(w.t("None."))
	}
	return block{Kind: table, Columns: []column{col(w.t("Value"), 3), numbers(w.t("Failed logins"), 1), col(w.t("Last"), 2)},
		Rows: rowsOf(top, func(t operations.AuthTally) []cell {
			return []cell{txt(t.Value), txt(number(t.Failures)), txt(micros(t.LastUs))}
		})}
}

func (w writer) autostart(l *operations.ReportList[operations.ReportEntry]) []block {
	cols := w.withCommand(4, col(w.t("Kind"), 1.8), col(w.t("Name"), 4.8), col(w.t("User"), 1.3), col(w.t("When"), 2.8))
	flagged := slices.ContainsFunc(l.Items, func(e operations.ReportEntry) bool { return len(e.Flags) > 0 })
	if flagged {
		cols = append(cols, col(w.t("Flags"), 1.8))
	}
	return listed(w, *l, tabled(cols...), func(e operations.ReportEntry) []cell {
		name := line{{Text: e.Name}}
		if !e.Enabled {
			name = append(name, span{Text: " " + w.t("(off)"), Style: soft})
		}
		name = append(name, span{Text: " " + withLine(e.Path, e.Line), Style: softCode})
		row := []cell{
			txt(w.word("autostart_kind", e.Kind)), one(name...), txt(e.User),
			one(span{Text: w.word("autostart_trigger", e.Trigger) + " "}, span{Text: e.Schedule, Style: code}),
		}
		if w.r.Commands {
			commands := cell{}
			for _, c := range e.Commands {
				commands.add(c.Command, code)
			}
			row = append(row, commands)
		}
		if flagged {
			row = append(row, w.flags("autostart_flag", e.Flags))
		}
		return row
	})
}

func (w writer) flags(group string, ids []string) cell {
	c := cell{}
	for _, id := range ids {
		c.add(w.word(group, id), plain)
	}
	return c
}

func (w writer) containers(l *operations.ReportContainers) []block {
	out := []block{para(text(w.count(l.Images, "%s image on the host.", "%s images on the host.")))}
	cols := w.withCommand(4, col(w.t("Name"), 2), col(w.t("Image"), 3), col(w.t("State"), 1), col(w.t("Ports"), 2), col(w.t("Flags"), 1.8))
	return append(out, listed(w, l.ReportList, tabled(cols...), func(c operations.ReportContainer) []cell {
		name, image := txt(c.Name), txt(c.Image)
		if c.Pod != "" {
			name.add(w.t("pod %s", c.Pod), soft)
		}
		runtime := c.Runtime
		if c.User != "" {
			runtime = w.t("%s, user %s", c.Runtime, c.User)
		}
		image.add(runtime, soft)
		row := []cell{name, image, txt(w.word("container_state", c.State)), lines(code, c.Ports...)}
		if w.r.Commands {
			row = append(row, mono(c.Command))
		}
		return append(row, w.flags("container_flag", c.Flags))
	})...)
}

func (w writer) environment(l *operations.ReportList[operations.ReportEnvVar]) []block {
	if w.r.Values {
		return listed(w, *l, tabled(col(w.t("Name"), 2), col(w.t("Value"), 5), numbers(w.t("Processes"), .9), numbers(w.t("Files"), .7)),
			func(v operations.ReportEnvVar) []cell {
				value := ""
				if v.Value != nil {
					value = *v.Value
				}
				return []cell{mono(v.Name), mono(value), txt(number(v.Processes)), txt(number(v.Files))}
			})
	}
	return append([]block{softPara(w.t("Names only."))}, listed(w, *l, block{Kind: list}, func(v operations.ReportEnvVar) []cell {
		uses := ""
		if v.Processes > 0 {
			uses = w.count(v.Processes, "%s process", "%s processes")
		}
		if v.Processes > 0 && v.Files > 0 {
			uses += w.t(", ")
		}
		if v.Files > 0 {
			uses += w.count(v.Files, "%s file", "%s files")
		}
		return []cell{one(span{Text: v.Name, Style: code}, span{Text: " " + uses, Style: soft})}
	})...)
}

func (w writer) history(h *operations.ReportHistory) []block {
	out := listed(w, h.Users, tabled(col(w.t("User"), 2), col(w.t("Shell"), 2), numbers(w.t("Commands"), 1), col(w.t("Last with a time"), 2)),
		func(u storage.CommandHistoryUse) []cell {
			return []cell{txt(u.Username), txt(u.Shell), txt(number(u.Commands)), txt(formatTime(u.LastUnix))}
		})
	if h.Recent == nil {
		return out
	}
	out = append(out, title(w.t("Last commands")))
	return append(out, listed(w, *h.Recent, tabled(col(w.t("When"), 1.3), col(w.t("User"), 1), col(w.t("Command"), 6)),
		func(c operations.ReportCommand) []cell {
			return []cell{txt(formatTime(c.AtUnix)), txt(c.Username), mono(c.Command)}
		})...)
}

func (w writer) processes(l *operations.ReportList[operations.ReportProcess]) []block {
	return listed(w, *l, tabled(w.withCommand(2, col(w.t("Name"), 2), col(w.t("User"), 1.2), numbers(w.t("Running"), .8))...),
		func(p operations.ReportProcess) []cell {
			row := []cell{txt(p.Name), txt(p.User)}
			if w.r.Commands {
				row = append(row, mono(p.Command))
			}
			return append(row, txt(number(p.Count)))
		})
}

func (w writer) items(l *operations.ReportItems) []block {
	var out []block
	if l.Source != "" {
		out = append(out, softPara(w.t("From %s.", l.Source)))
	}
	return append(out, listed(w, l.ReportList, block{Kind: list}, func(f operations.HostFact) []cell {
		return []cell{one(span{Text: f.Name}, span{Text: " " + f.Value, Style: soft})}
	})...)
}
