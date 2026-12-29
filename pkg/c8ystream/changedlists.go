package c8ystream

import (
	"slices"
	"sync"
)

// changedLists has the lists which a command changes, for a platform which only
// takes a list as a whole: each change reads the list and sends all of it. The
// items of a pipe can run at the same time (--workers), and one change would undo
// the other, so the changes of the same list wait for each other.
type changedLists[K comparable, T any] struct {
	mu    sync.Mutex
	lists map[K]*changedList[T]
}

type changedList[T any] struct {
	sync.Mutex
	// dry are the items which a dry run would have left. The platform does not
	// have them, and the next request of the dry run is based on them.
	dry   []T
	isDry bool
}

// lock waits for the other changes of the list. The caller unlocks it.
func (l *changedLists[K, T]) lock(key K) *changedList[T] {
	l.mu.Lock()
	list, ok := l.lists[key]
	if !ok {
		if l.lists == nil {
			l.lists = map[K]*changedList[T]{}
		}
		list = &changedList[T]{}
		l.lists[key] = list
	}
	l.mu.Unlock()
	list.Lock()
	return list
}

// current returns the items which the platform has, or the ones a dry run would
// have left.
func (l *changedList[T]) current(items []T) []T {
	if l.isDry {
		return slices.Clone(l.dry)
	}
	return items
}

func (l *changedList[T]) setDry(items []T) { l.isDry, l.dry = true, items }
