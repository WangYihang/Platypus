package alerts

import (
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

func listener(port int) string {
	return fmt.Sprintf(`listener {"proto":"tcp","address":"0.0.0.0","port":%d,"scope":"all","programs":[]}`, port)
}

func TestNewItems(t *testing.T) {
	w := newItemsWorld(t)
	var all hostaudit.Coverage
	ports := func(numbers ...int) {
		w.now = w.now.Add(time.Hour)
		lines := []string{`resolver {"address":"9.9.9.9","path":"/etc/resolv.conf","line":1}`}
		for _, n := range numbers {
			lines = append(lines, listener(n))
		}
		w.audited(storage.InventoryKindNetworkSecurity, all, lines...)
	}
	detail := regexp.MustCompile(`^It came between 20\S+ \S+ UTC and 20\S+ \S+ UTC\.$`)
	open := func() []string { return w.titles(storage.AlertOpen) }
	ports(22)
	ports(22, 80) // the rule is off
	w.enable(storage.AlertItemNew, true)
	ports(22, 80)
	w.want(open())
	ports(22, 80, 443, 6379)
	w.want(open(), "New: Port 443/tcp on 0.0.0.0", "New: Port 6379/tcp on 0.0.0.0")
	for _, a := range w.alerts(storage.AlertOpen) {
		if a.Severity != storage.SeverityMedium || !detail.MatchString(a.Detail) {
			t.Errorf("alert = %+v", a)
		}
	}
	// A preview counts the one from before the rule was on.
	p, err := PreviewRule(t.Context(), w.db, *w.rule(storage.AlertItemNew), w.now, 0)
	if err != nil || p.Found != 3 || p.Hosts != 1 || len(p.Examples) != 3 || p.Examples[2].Title != "Port 80/tcp on 0.0.0.0" || p.Examples[2].Detail == "" {
		t.Errorf("preview = %+v, %v", p, err)
	}
	none := *w.rule(storage.AlertItemNew)
	none.Scope.Tag = "env=none"
	if p, err := PreviewRule(t.Context(), w.db, none, w.now, 0); err != nil || p.Found != 0 {
		t.Errorf("preview of no host = %+v, %v", p, err)
	}
	// Acknowledging finishes them. Many at once are one.
	w.ack(w.alerts(storage.AlertOpen))
	w.want(open())
	many := []int{22, 80, 443, 6379}
	for n := range maxNewItems + 1 {
		many = append(many, 9000+n)
	}
	ports(many...)
	w.want(open(), "New: 11 ports")
	if a := w.alerts(storage.AlertOpen)[0]; a.Count != 11 {
		t.Errorf("count = %d", a.Count)
	}
	// Only what the rule names.
	w.ack(w.alerts(storage.AlertOpen))
	w.change(w.rule(storage.AlertItemNew), func(r *storage.AlertRule) { r.Params = Params{Items: []string{"entry"}}.JSON() })
	ports(append(many, 25)...)
	w.want(open())
	// Reading a rule leaves the built-in one as it is.
	if got := KindOf(storage.AlertItemNew).Params.Items; !slices.Equal(got, []string{"entry", "container", "port"}) {
		t.Errorf("built-in items = %v", got)
	}
}
