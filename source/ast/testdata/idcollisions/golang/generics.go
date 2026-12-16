package fixture

// Methods of one name on three generic types in one file (#759).

type Box[T any] struct{ v T }

type List[T any] struct{ v []T }

type Pair[K comparable, V any] struct{ m map[K]V }

func (b *Box[T]) Get() T { return b.v }

func (l List[T]) Get() T { return l.v[0] }

func (p *Pair[K, V]) Get(k K) V { return p.m[k] }
