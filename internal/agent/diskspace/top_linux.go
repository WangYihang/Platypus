package diskspace

import "slices"

// top keeps the n items with the highest values, the highest first.
type top[T any] struct {
	n     int
	value func(T) uint64
	items []T
}

// fits reports whether an item of this value would be kept.
func (t *top[T]) fits(value uint64) bool {
	return len(t.items) < t.n || value > t.value(t.items[len(t.items)-1])
}

// add keeps item, for which fits is true, and returns the one it replaces.
func (t *top[T]) add(item T) (dropped T, full bool) {
	if full = len(t.items) == t.n; full {
		dropped = t.items[t.n-1]
		t.items = t.items[:t.n-1]
	}
	t.items = insert(t.items, item, t.value)
	return dropped, full
}

// insert adds item to a list that has the highest values first.
func insert[T any](items []T, item T, value func(T) uint64) []T {
	at, _ := slices.BinarySearchFunc(items, value(item), func(have T, v uint64) int {
		if value(have) >= v {
			return -1
		}
		return 1
	})
	return slices.Insert(items, at, item)
}
