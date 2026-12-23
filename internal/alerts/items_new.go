package alerts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Items are the types of item, as storage.InventoryChange has them, that a
// rule can tell of when they are new: an autostart entry, a container, a
// port, a program.
var Items = []string{"entry", "container", "port", "program"}

// itemNames are Items in words, for more than one.
var itemNames = map[string]string{"entry": "autostart entries", "container": "containers", "port": "ports", "program": "programs"}

// maxNewItems is how many new items of a type one collection opens an alert
// each for. More are one alert: something was installed or deployed.
const maxNewItems = 10

// checkItems returns items without doubles in the order of Items, or those
// of the built-in rule when there are none.
func (k *Kind) checkItems(items []string) ([]string, error) {
	if len(items) == 0 {
		return k.Params.Items, nil
	}
	if len(k.Params.Items) == 0 {
		return nil, errors.New("this kind of rule has no items")
	}
	for _, it := range items {
		if !slices.Contains(Items, it) {
			return nil, fmt.Errorf("items: %q is not one of %s", it, strings.Join(Items, ", "))
		}
	}
	return slices.DeleteFunc(slices.Clone(Items), func(it string) bool { return !slices.Contains(items, it) }), nil
}

// newItems adds the alerts about what out says is new on the host.
func (in *input) newItems(out *storage.AlertChanges) {
	added := map[string][]storage.InventoryChange{}
	for _, c := range out.Changed {
		if c.Change == storage.ChangeAdded {
			c.SeenAt = out.Items.At
			added[c.Item] = append(added[c.Item], c)
		}
	}
	for _, r := range in.of(storage.AlertItemNew) {
		for _, item := range r.Items {
			out.Raise = append(out.Raise, in.newOf(r, item, added[item])...)
		}
	}
}

// newOf are the alerts of r about the new items of one type.
func (in *input) newOf(r rule, item string, added []storage.InventoryChange) []storage.AlertRaise {
	if len(added) > maxNewItems {
		titles := make([]string, 0, 3)
		for _, c := range added[:cap(titles)] {
			titles = append(titles, c.Title)
		}
		a := in.raise(r, item, r.Severity, sentence.Of("items_new", "New: %d %s", "count", len(added), "item", sentence.Word{ID: item, English: itemNames[item]}),
			sentence.Of("and_more", "%s and %d more.", "names", strings.Join(titles, ", "), "more", len(added)-len(titles)).And(itemSeen(&added[0])))
		a.Count = int64(len(added))
		return []storage.AlertRaise{a}
	}
	out := make([]storage.AlertRaise, len(added))
	for i := range added {
		c := &added[i]
		out[i] = in.raise(r, item+" "+c.ItemKey, r.Severity, sentence.Of("item_new", "New: %s", "name", c.Title), itemSeen(c))
	}
	return out
}

// itemSeen says when c happened, which is between two collections.
func itemSeen(c *storage.InventoryChange) sentence.Text {
	return sentence.Of("item_when", "It came between %s and %s.", "from", utc(time.Unix(c.AfterAt, 0)), "to", utc(time.Unix(c.SeenAt, 0)))
}
