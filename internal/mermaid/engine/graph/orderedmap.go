// Package graph parses and renders Mermaid flowchart/graph diagrams into
// Unicode or ASCII box-drawing text.
package graph

type orderedEntry[K comparable, V any] struct {
	key   K
	value V
}

type orderedMap[K comparable, V any] struct {
	index map[K]int
	items []orderedEntry[K, V]
}

func newOrderedMap[K comparable, V any]() *orderedMap[K, V] {
	return &orderedMap[K, V]{
		index: make(map[K]int),
	}
}

func (m *orderedMap[K, V]) get(key K) (V, bool) {
	idx, ok := m.index[key]
	if !ok {
		var zero V
		return zero, false
	}
	return m.items[idx].value, true
}

func (m *orderedMap[K, V]) set(key K, value V) {
	if idx, ok := m.index[key]; ok {
		m.items[idx].value = value
		return
	}
	m.index[key] = len(m.items)
	m.items = append(m.items, orderedEntry[K, V]{key: key, value: value})
}

func (m *orderedMap[K, V]) entries() []orderedEntry[K, V] {
	return m.items
}
