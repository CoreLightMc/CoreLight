package server

// items are the items that lie in a world.
func (w *World) items() map[*DroppedItem]struct{} { return itemsOf(w.entities) }

func (c *column) items() map[*DroppedItem]struct{} { return itemsOf(c.entities) }

func itemsOf(m map[int64]Entity) map[*DroppedItem]struct{} {
	out := map[*DroppedItem]struct{}{}
	for _, e := range m {
		if d, ok := e.(*DroppedItem); ok {
			out[d] = struct{}{}
		}
	}
	return out
}
