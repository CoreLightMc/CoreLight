package server

import (
	"math"
	"strings"
	"unicode/utf8"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const (
	mostPages     = 50
	longestPage   = 512 // characters
	longestTitle  = 32
	writtenBook   = "minecraft:written_book"
	writableBook  = "minecraft:writable_book"
	lecternRadius = 15
)

// PlayerEditBookEvent is called when a player writes in a book or signs it.
type PlayerEditBookEvent struct {
	Cancellable
	Player *Player
	Old    item.Stack
	New    item.Stack // plugins may change it
	Signed bool
}

// LecternPageChangeEvent is called before a page of a book on a lectern is turned. The first page is 0.
type LecternPageChangeEvent struct {
	Cancellable
	Player *Player
	World  *World
	Pos    world.BlockPos
	Page   int
}

// BookPages is the text on the pages of a book, for both kinds of books.
func BookPages(s item.Stack) (out []string) {
	if l := s.NBT.GetListTag("pages"); l != nil {
		for _, v := range l.Values {
			c, _ := v.(*nbt.Compound)
			out = append(out, c.GetString("text"))
		}
	}
	return out
}

func withPages(s item.Stack, pages []string) item.Stack {
	l := nbt.NewList()
	for _, t := range pages {
		l.Append(nbt.NewCompound().SetString("text", t).SetString("photoname", ""))
	}
	return s.WithTag("pages", l)
}

// NewBook makes a signed book.
func NewBook(title, author string, pages ...string) item.Stack {
	s := withPages(item.Must(writtenBook, 1), pages)
	return s.WithTag("title", nbt.String(title)).WithTag("author", nbt.String(author)).WithTag("generation", nbt.Int(0)).WithTag("xuid", nbt.String(""))
}

func (p *Player) editBook(pk *packet.BookEditPacket) {
	slot := int(pk.InventorySlot)
	if pk.InventorySlot < 0 || slot >= p.inv.Size() || p.mode == Spectator {
		return
	}
	old := p.inv.Item(slot)
	if old.Name != writableBook {
		return
	}
	refuse := func() {
		if t := p.view.of(p.inv); t != nil {
			t.pending[slot] = struct{}{}
		}
	}
	clean := func(s string, most int) (string, bool) {
		s = Clean(s)
		return s, utf8.ValidString(s) && utf8.RuneCountInString(s) <= most
	}
	pages := BookPages(old)
	at, other := pk.PageNumber, pk.SecondaryPageNumber
	now, signed, ok := old, false, true
	switch pk.Type {
	case packet.BookEditPacket_TYPE_REPLACE_PAGE, packet.BookEditPacket_TYPE_ADD_PAGE:
		var text string
		if text, ok = clean(pk.Text, longestPage); !ok || at < 0 || at >= mostPages {
			refuse()
			return
		}
		if pk.Type == packet.BookEditPacket_TYPE_ADD_PAGE && int(at) < len(pages) {
			pages = append(pages[:at:at], append([]string{text}, pages[at:]...)...)
			break
		}
		for int(at) >= len(pages) {
			pages = append(pages, "")
		}
		pages[at] = text
	case packet.BookEditPacket_TYPE_DELETE_PAGE:
		if at < 0 || int(at) >= len(pages) {
			return
		}
		pages = append(pages[:at:at], pages[at+1:]...)
	case packet.BookEditPacket_TYPE_SWAP_PAGES:
		if min(at, other) < 0 || int(max(at, other)) >= mostPages {
			return
		}
		for int(max(at, other)) >= len(pages) {
			pages = append(pages, "")
		}
		pages[at], pages[other] = pages[other], pages[at]
	case packet.BookEditPacket_TYPE_SIGN_BOOK:
		title, ok := clean(strings.ReplaceAll(pk.Title, "\n", " "), longestTitle)
		if !ok || strings.TrimSpace(title) == "" {
			refuse()
			return
		}
		now, signed = NewBook(title, p.Name()), true
		now.NBT.SetString("xuid", p.XUID())
	default:
		return
	}
	if len(pages) > mostPages && len(pages) > len(BookPages(old)) {
		refuse()
		return
	}
	now = withPages(now, pages)
	if signed && old.CustomName() != "" {
		now = now.WithCustomName(old.CustomName())
	}
	e := emit(p, &PlayerEditBookEvent{Player: p, Old: old, New: now, Signed: signed})
	if e.Cancelled() || !p.inv.Item(slot).Equal(old) {
		refuse()
		return
	}
	p.inv.SetItem(slot, e.New)
}

// ---- lecterns

func isBook(s item.Stack) bool {
	return !s.Empty() && (s.Name == writtenBook || s.Name == writableBook)
}

// useLectern puts a book on a lectern. With a book on it, the game opens it by itself.
func (p *Player) useLectern(pos world.BlockPos, id block.ID) bool {
	w, held := p.loc.World, p.HeldItem()
	t := w.tileOf(pos, id)
	if t.GetCompoundTag("book").Len() > 0 {
		return true
	}
	if !isBook(held) || !p.useUp(held) {
		return false
	}
	t.SetTag("book", held.WithCount(1).Save(-1)).SetByte("hasBook", 1).SetInt("page", 0).SetInt("totalPages", int64(len(BookPages(held))))
	w.SetTile(pos, t)
	w.Sound(pos, types.LevelSoundEvent_ITEM_BOOK_PUT)
	return true
}

// takeBook is a hit on a lectern with a book.
func (p *Player) takeBook(pos world.BlockPos, id block.ID) bool {
	w := p.loc.World
	if id.Vanilla() != "lectern" || p.mode == Spectator || p.mode == Adventure {
		return false
	}
	t := w.Tile(pos)
	tag := t.GetCompoundTag("book")
	if tag.Len() == 0 {
		return false
	}
	s, _, err := item.Load(tag)
	if err != nil {
		return true // it stays there until the server knows it again
	}
	t.Remove("book", "page", "totalPages")
	w.SetTile(pos, t.SetByte("hasBook", 0))
	w.DropItem(Vec3{X: float64(pos.X) + 0.5, Y: float64(pos.Y) + 1, Z: float64(pos.Z) + 0.5}, s, nil)
	return true
}

func (p *Player) turnPage(pk *packet.LecternUpdatePacket) {
	b := pk.BlockPosition
	if b == nil || p.mode == Spectator {
		return
	}
	w, pos := p.loc.World, world.BlockPos{X: int32(b.X), Y: int32(b.Y), Z: int32(b.Z)}
	id := w.loaded(pos)
	if id == block.Missing || id.Vanilla() != "lectern" || Distance(p.loc.Pos, middle(pos)) > lecternRadius {
		return
	}
	t := w.Tile(pos)
	s, _, err := item.Load(t.GetCompoundTag("book"))
	if err != nil || t.GetCompoundTag("book").Len() == 0 || pk.Page < 0 || int(pk.Page) >= max(1, len(BookPages(s))) || pk.Page == t.GetInt("page") {
		return
	}
	e := emit(p, &LecternPageChangeEvent{Player: p, World: w, Pos: pos, Page: int(pk.Page)})
	if e.Cancelled() || w.loaded(pos) != id {
		w.refresh(pos)
		return
	}
	w.SetTile(pos, t.SetInt("page", int64(e.Page)))
	w.change(pos, id.WithBit("powered_bit", true))
	w.later(2, func() {
		if now := w.loaded(pos); now != block.Missing && now.Is(id) {
			w.change(pos, now.WithBit("powered_bit", false))
		}
	})
}

// ---- bookshelves with places for books

// shelfSlot finds the place in a chiseled bookshelf that was clicked. ok is false for the other sides.
func shelfSlot(front, face block.Face, hit Vec3) (slot int, ok bool) {
	if face != front || front.Vertical() {
		return 0, false
	}
	x := 0.0 // from the left, as the player sees it
	switch front {
	case block.North:
		x = 1 - hit.X
	case block.South:
		x = hit.X
	case block.West:
		x = hit.Z
	case block.East:
		x = 1 - hit.Z
	}
	slot = min(2, int(math.Floor(x*3)))
	if hit.Y < 0.5 {
		slot += 3
	}
	return slot, true
}

func (p *Player) useShelf(pos world.BlockPos, id block.ID, face block.Face, hit Vec3) bool {
	front, _ := id.Facing()
	slot, ok := shelfSlot(front, face, hit)
	if !ok {
		return false
	}
	w, held := p.loc.World, p.HeldItem()
	t := w.tileOf(pos, id)
	items := make([]nbt.Tag, 6)
	if l := t.GetListTag("Items"); l != nil {
		copy(items, l.Values)
	}
	for i := range items {
		if c, _ := items[i].(*nbt.Compound); c == nil {
			items[i] = item.Stack{}.Save(-1)
		}
	}
	bit := 1 << slot
	if id.Int("books_stored")&bit != 0 {
		s, _, err := item.Load(items[slot].(*nbt.Compound))
		if err != nil && items[slot].(*nbt.Compound).GetString("Name") != "" {
			return true // it stays there until the server knows it again
		}
		items[slot] = item.Stack{}.Save(-1)
		if err == nil && !s.Empty() {
			if held.Empty() {
				p.SetHeldItem(s)
			} else {
				p.Give(s)
			}
		}
		w.Sound(pos, types.LevelSoundEvent_ITEM_BOOK_PUT)
	} else {
		if !item.HasTag(held.Name, "minecraft:bookshelf_books") || !p.useUp(held) {
			return true
		}
		items[slot] = held.WithCount(1).Save(-1)
		w.Sound(pos, types.LevelSoundEvent_ITEM_BOOK_PUT)
	}
	w.SetTile(pos, t.SetTag("Items", nbt.NewList(items...)).SetInt("LastInteractedSlot", int64(slot+1)))
	w.change(pos, id.WithInt("books_stored", id.Int("books_stored")^bit))
	return true
}
