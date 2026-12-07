package watchlist

import (
	"maps"
	"slices"
	"sync"

	cat "github.com/dounx/cat/sdk/go"
)

type List[T comparable] struct {
	Field string
	Parse func(params map[string]any) ([]T, error)
	Key   func(T) string
	Merge func(kept T, wanted []T)

	mu    sync.Mutex
	base  map[string]any
	fixed []T
	items []T
	asked map[string][]string
}

func (l *List[T]) Init(cfg map[string]any) error {
	base := maps.Clone(cfg)
	delete(base, l.Field)
	l.mu.Lock()
	l.base = base
	l.mu.Unlock()
	fixed, err := l.Parse(cfg)
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.fixed, l.asked = fixed, nil
	l.items = l.join(nil, fixed)
	l.mu.Unlock()
	return nil
}

func (l *List[T]) join(have []T, wanted []T) []T {
	old := map[string]T{}
	for _, it := range have {
		old[l.Key(it)] = it
	}
	var items []T
	same := map[string][]T{}
	for _, it := range wanted {
		k := l.Key(it)
		if same[k] == nil {
			if o, ok := old[k]; ok {
				items = append(items, o)
			} else {
				items = append(items, it)
			}
		}
		same[k] = append(same[k], it)
	}
	if l.Merge != nil {
		for _, it := range items {
			l.Merge(it, same[l.Key(it)])
		}
	}
	return items
}

func (l *List[T]) read(list []cat.Trigger) (items []T, by map[string][]string, errs map[string]string) {
	by, errs = map[string][]string{}, map[string]string{}
	l.mu.Lock()
	base := l.base
	l.mu.Unlock()
	for _, t := range list {
		params := maps.Clone(base)
		if params == nil {
			params = map[string]any{}
		}
		maps.Copy(params, t.Params)
		found, err := l.Parse(params)
		if err != nil {
			errs[t.ID] = err.Error()
			continue
		}
		for _, it := range found {
			k := l.Key(it)
			items = append(items, it)
			if !slices.Contains(by[k], t.ID) {
				by[k] = append(by[k], t.ID)
			}
		}
	}
	return items, by, errs
}

func (l *List[T]) Check(list []cat.Trigger) map[string]string {
	_, _, errs := l.read(list)
	return errs
}

func (l *List[T]) Ask(list []cat.Trigger) (added []T, errs map[string]string) {
	found, by, errs := l.read(list)
	l.mu.Lock()
	defer l.mu.Unlock()
	have := map[string]bool{}
	for _, it := range l.items {
		have[l.Key(it)] = true
	}
	items := l.join(l.items, append(slices.Clone(l.fixed), found...))
	for _, it := range items {
		if !have[l.Key(it)] {
			added = append(added, it)
		}
	}
	l.items, l.asked = items, by
	return added, errs
}

func (l *List[T]) Items() []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.items)
}

func (l *List[T]) AskedBy(key string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.asked[key])
}
