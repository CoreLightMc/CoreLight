package server

import (
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/network"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
)

// Priority orders the handlers of an event. Lowest runs first; the last to run has the final word.
type Priority int

const (
	Lowest Priority = iota
	Low
	Normal
	High
	Highest
	// Monitor is for watching only: such a handler must not change the event.
	Monitor
)

// Cancellable is part of events that can be stopped.
type Cancellable struct{ cancelled bool }

// Cancel stops what the event is about.
func (c *Cancellable) Cancel() { c.cancelled = true }

// Uncancel lets it happen after all.
func (c *Cancellable) Uncancel() { c.cancelled = false }

// Cancelled tells whether the event is stopped.
func (c *Cancellable) Cancelled() bool { return c.cancelled }

type cancellable interface{ Cancelled() bool }

type handler struct {
	plugin         *Context
	priority       Priority
	evenIfCanceled bool
	what           string // for the log and the timings
	call           func(any)
}

// events holds the handlers. The map is never changed, only replaced, so that all worlds can read it at the same time.
type events struct {
	mu     sync.Mutex
	byType atomic.Pointer[map[reflect.Type][]handler]
}

func (e *events) of(t reflect.Type) []handler {
	if m := e.byType.Load(); m != nil {
		return (*m)[t]
	}
	return nil
}

func (e *events) change(f func(map[reflect.Type][]handler)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := map[reflect.Type][]handler{}
	if old := e.byType.Load(); old != nil {
		maps.Copy(m, *old)
	}
	f(m)
	e.byType.Store(&m)
}

// On calls f for every event of its type, such as:
//
//	server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) { ... })
//
// Events run in the loop of the world where they happen, so handlers can run at the same time in several worlds: what a
// plugin shares between them needs a lock. An event's own player and world may be used freely in it; for others see Player.Do.
//
// Handlers don't see events that were cancelled before them, except with OnAll.
func On[E any](ctx *Context, p Priority, f func(*E)) { listen(ctx, p, false, f) }

// OnAll is On for a handler that also wants the cancelled events.
func OnAll[E any](ctx *Context, p Priority, f func(*E)) { listen(ctx, p, true, f) }

func listen[E any](ctx *Context, p Priority, all bool, f func(*E)) {
	t := reflect.TypeFor[E]()
	ctx.Server.events.change(func(m map[reflect.Type][]handler) {
		hs := append(slices.Clone(m[t]), handler{ctx, p, all, "event " + t.Name(), func(e any) { f(e.(*E)) }})
		slices.SortStableFunc(hs, func(a, b handler) int { return int(a.priority - b.priority) })
		m[t] = hs
	})
}

// Call passes an event to its handlers and returns it. Plugins can call events of their own types as well.
func Call[E any](s *Server, e *E) *E { return callIn(nil, s, e) }

// emit is Call for an event of a player or world, in the loop where they are. While timings are taken it's much faster, because
// it needn't find out which loop this is.
func emit[E any](at interface{ calling() (*Server, *loop) }, e *E) *E {
	s, l := at.calling()
	return callIn(l, s, e)
}

func (p *Player) calling() (*Server, *loop) { return p.s, p.loop() }
func (w *World) calling() (*Server, *loop)  { return w.s, &w.loop }

func callIn[E any](l *loop, s *Server, e *E) *E {
	for _, h := range s.events.of(reflect.TypeFor[E]()) {
		if c, ok := any(e).(cancellable); ok && c.Cancelled() && !h.evenIfCanceled {
			continue
		}
		h.plugin.protectIn(l, h.what, func() { h.call(e) })
	}
	return e
}

func hasHandlers[E any](s *Server) bool { return len(s.events.of(reflect.TypeFor[E]())) > 0 }

func (e *events) removePlugin(ctx *Context) {
	e.change(func(m map[reflect.Type][]handler) {
		for t, hs := range m {
			m[t] = slices.DeleteFunc(slices.Clone(hs), func(h handler) bool { return h.plugin == ctx })
		}
	})
}

type (
	// PlayerPreLoginEvent is called when it's known who wants to join, before anything is loaded.
	// Setting Refuse to a message keeps the player out.
	PlayerPreLoginEvent struct {
		Login  *network.Login
		Refuse string
	}
	// PlayerLoginEvent is called when the player's data is loaded, before the world is sent. Player.Teleport works here.
	PlayerLoginEvent struct {
		Player *Player
		Refuse string
	}
	// PlayerJoinEvent is called when the player is in the world.
	PlayerJoinEvent struct {
		Player  *Player
		Message string // sent to everyone; "" for none
	}
	// PlayerQuitEvent is called when a player who had joined leaves.
	PlayerQuitEvent struct {
		Player  *Player
		Message string
		Reason  string
	}
	// PlayerKickEvent is called before a player is kicked.
	PlayerKickEvent struct {
		Cancellable
		Player *Player
		Reason string
	}
	// PlayerChatEvent is called for a chat message.
	PlayerChatEvent struct {
		Cancellable
		Player     *Player
		Message    string
		Format     func(p *Player, message string) string
		Recipients []CommandSender
	}
	// CommandEvent is called before a player or the console runs a command. Line has no slash.
	CommandEvent struct {
		Cancellable
		Sender CommandSender
		Line   string
	}
	// PlayerMoveEvent is called when a player moves or looks around.
	PlayerMoveEvent struct {
		Cancellable
		Player   *Player
		From, To Location
	}
	// PlayerTeleportEvent is called before a player is teleported. To may be changed.
	PlayerTeleportEvent struct {
		Cancellable
		Player   *Player
		From, To Location
	}
	// PlayerChangeWorldEvent is called when a player has arrived in another world, in the new world's loop.
	PlayerChangeWorldEvent struct {
		Player   *Player
		From, To *World
	}
	// PlayerGameModeChangeEvent is called before the game mode changes.
	PlayerGameModeChangeEvent struct {
		Cancellable
		Player *Player
		Mode   GameMode
	}
	// PlayerToggleSneakEvent is called when the player starts or stops sneaking.
	PlayerToggleSneakEvent struct {
		Player *Player
		On     bool
	}
	// PlayerToggleSprintEvent is called when the player starts or stops sprinting.
	PlayerToggleSprintEvent struct {
		Player *Player
		On     bool
	}
	// PlayerToggleFlightEvent is called when the player starts or stops flying.
	PlayerToggleFlightEvent struct {
		Cancellable
		Player *Player
		On     bool
	}
	// PlayerHealEvent is called before a player gets health back.
	PlayerHealEvent struct {
		Cancellable
		Player *Player
		Amount float64
		Cause  HealCause
	}
	// PlayerDeathEvent is called when a player has died.
	PlayerDeathEvent struct {
		Player        *Player
		Killer        *Player // nil if nobody did it
		Cause         Cause
		Drops         []item.Stack // what falls out; plugins may change it
		KeepInventory bool
		KeepXP        bool
		XP            int    // the experience that falls out
		Message       string // sent to everyone; "" for none
		ScreenMessage string // for the death screen
	}
	// PlayerRespawnEvent is called when a dead player comes back. To may be changed.
	PlayerRespawnEvent struct {
		Player *Player
		To     Location
	}
	// PlayerIgniteEvent is called before a player begins to burn.
	PlayerIgniteEvent struct {
		Cancellable
		Player  *Player
		Seconds int
	}
	// PlayerMotionEvent is called before the server pushes a player, for example by a hit.
	PlayerMotionEvent struct {
		Cancellable
		Player *Player
		Motion Vec3
	}
	// PlayerInteractPlayerEvent is called when a player right-clicks another one.
	PlayerInteractPlayerEvent struct {
		Player, Target *Player
		Item           item.Stack
	}
	// PlayerExhaustEvent is called when something makes a player hungry.
	PlayerExhaustEvent struct {
		Cancellable
		Player *Player
		Amount float64
		Cause  ExhaustCause
	}
	// PlayerItemConsumeEvent is called before a player eats or drinks something.
	PlayerItemConsumeEvent struct {
		Cancellable
		Player *Player
		Item   item.Stack
		Leaves item.Stack // what remains, such as an empty bottle
	}
	// PlayerEffectAddEvent is called before a player gets an effect. Plugins may change it, but not its type.
	PlayerEffectAddEvent struct {
		Cancellable
		Player *Player
		Effect effect.Effect
	}
	// PlayerEffectRemoveEvent is called before an effect ends.
	PlayerEffectRemoveEvent struct {
		Cancellable
		Player *Player
		Effect effect.Effect
	}
	// PlayerExperienceChangeEvent is called before the experience changes.
	PlayerExperienceChangeEvent struct {
		Cancellable
		Player   *Player
		Level    int
		Progress float64 // to the next level, from 0 to 1
	}
	// FarmlandTrampleEvent is called before a player turns farmland into dirt by falling on it.
	FarmlandTrampleEvent struct {
		Cancellable
		Player *Player
		World  *World
		Pos    world.BlockPos
	}
	// PlayerJumpEvent is called when the player jumps.
	PlayerJumpEvent struct{ Player *Player }
	// BlockBreakEvent is called before a player breaks a block.
	BlockBreakEvent struct {
		Cancellable
		Player *Player
		World  *World
		Pos    world.BlockPos
		Block  block.ID
		Item   item.Stack   // what the player holds
		Drops  []item.Stack // what will fall out; plugins may change it. It's empty in the creative mode.
		XP     int          // the experience that will fall out
	}
	// BlockPlaceEvent is called before a player places a block.
	BlockPlaceEvent struct {
		Cancellable
		Player  *Player
		World   *World
		Pos     world.BlockPos
		Block   block.ID       // the new block; plugins may change it if it isn't in two parts
		Item    item.Stack     // what the player holds
		Against world.BlockPos // the block that was clicked
	}
	// PlayerBucketFillEvent is called before a player takes water, lava or snow with a bucket.
	PlayerBucketFillEvent struct {
		Cancellable
		Player *Player
		World  *World
		Pos    world.BlockPos
		Block  block.ID   // what goes into the bucket
		Bucket item.Stack // the empty one
		Result item.Stack // what the player gets for it; plugins may change it
	}
	// PlayerBucketEmptyEvent is called before a player pours out a bucket.
	PlayerBucketEmptyEvent struct {
		Cancellable
		Player *Player
		World  *World
		Pos    world.BlockPos
		Block  block.ID // what will be there; plugins may change it
		Bucket item.Stack
		Result item.Stack
	}
	// BlockGrowEvent is called before a plant grows, except for those that grow in several blocks; see StructureGrowEvent.
	BlockGrowEvent struct {
		BlockChange
		Player *Player // who has used bone meal, or nil
	}
	// StructureGrowEvent is called before a tree or another plant of several blocks grows. Plugins may change the blocks.
	StructureGrowEvent struct {
		Cancellable
		World  *World
		Pos    world.BlockPos
		Blocks map[world.BlockPos]block.ID
		Player *Player // who has used bone meal, or nil
	}
	// BlockSpreadEvent is called before water, lava, fire, grass, ... comes to a block from another one.
	BlockSpreadEvent struct {
		BlockChange
		Source world.BlockPos
	}
	// BlockFormEvent is called before blocks turn into another one because they touch: lava and water make stone, concrete gets hard.
	BlockFormEvent struct {
		BlockChange
		Source world.BlockPos // the block that causes it
	}
	// BlockMeltEvent is called before ice or snow melts.
	BlockMeltEvent struct{ BlockChange }
	// BlockDeathEvent is called before a coral dies.
	BlockDeathEvent struct{ BlockChange }
	// BlockBurnEvent is called before fire destroys a block.
	BlockBurnEvent struct {
		Cancellable
		World *World
		Pos   world.BlockPos
		Block block.ID
		Fire  world.BlockPos
	}
	// LeavesDecayEvent is called before leaves without a tree fall apart.
	LeavesDecayEvent struct {
		Cancellable
		World *World
		Pos   world.BlockPos
		Block block.ID
	}
	// FarmlandHydrationEvent is called before farmland gets wetter or drier, from 0 to 7.
	FarmlandHydrationEvent struct {
		Cancellable
		World    *World
		Pos      world.BlockPos
		Old, New int
	}
	// InventoryOpenEvent is called before a player looks into a chest or the like.
	InventoryOpenEvent struct {
		Cancellable
		Player    *Player
		World     *World
		Pos       world.BlockPos
		Inventory *Inventory // of a big chest, the first half
	}
	// InventoryCloseEvent is called when a player stops looking into a chest.
	InventoryCloseEvent struct {
		Player    *Player
		World     *World
		Pos       world.BlockPos
		Inventory *Inventory
	}
	// CraftItemEvent is called before a player makes something: in the crafting grid, or at any of the tables.
	CraftItemEvent struct {
		Cancellable
		Player  *Player
		Station string       // where, such as "crafting_table", "anvil", "enchanting_table" or "smithing_table"
		Recipe  *item.Recipe // nil at an anvil, an enchanting table, a grindstone and a loom
		Times   int
		Input   []item.Stack // what is used up; don't change it
		Output  []item.Stack // what is made; don't change it
	}
	// PlayerUseAnvilEvent is called when a player wants to take something out of an anvil. The CraftItemEvent follows
	// if they have enough levels.
	PlayerUseAnvilEvent struct {
		Cancellable
		Player   *Player
		World    *World
		Pos      world.BlockPos
		Item     item.Stack
		Material item.Stack // may be empty
		Result   item.Stack // can be changed
		Cost     int        // levels; can be changed
	}
	// PlayerEnchantOptionsEvent is called when an enchanting table makes its offers for an item.
	PlayerEnchantOptionsEvent struct {
		Player  *Player
		World   *World
		Pos     world.BlockPos
		Item    item.Stack
		Options []item.EnchantOption // up to three; can be changed
	}
	// FurnaceBurnEvent is called when a furnace is about to burn a piece of fuel.
	FurnaceBurnEvent struct {
		Cancellable
		World *World
		Pos   world.BlockPos
		Fuel  item.Stack
		Time  int // ticks; can be changed
	}
	// FurnaceSmeltEvent is called when a furnace has smelted something.
	FurnaceSmeltEvent struct {
		Cancellable
		World  *World
		Pos    world.BlockPos
		Source item.Stack
		Result item.Stack // can be changed
	}
	// BrewItemEvent is called when a brewing stand has made a potion.
	BrewItemEvent struct {
		Cancellable
		World      *World
		Pos        world.BlockPos
		Ingredient item.Stack
		Source     item.Stack
		Result     item.Stack // can be changed
	}
	// PlayerInteractEvent is called when a player clicks on a block.
	PlayerInteractEvent struct {
		Cancellable
		Player *Player
		World  *World
		Pos    world.BlockPos
		Block  block.ID
		Face   int
		Left   bool       // left click (hit) instead of right click (use)
		Item   item.Stack // what the player holds
	}
	// PlayerItemHeldEvent is called before the player selects another slot of the hotbar.
	PlayerItemHeldEvent struct {
		Cancellable
		Player *Player
		Slot   int
		Item   item.Stack // what is in the new slot
	}
	// PlayerItemUseEvent is called when a player uses the item in the hand without clicking on a block.
	PlayerItemUseEvent struct {
		Cancellable
		Player *Player
		Item   item.Stack
	}
	// PlayerBlockPickEvent is called when a player picks a block with the middle mouse button.
	PlayerBlockPickEvent struct {
		Cancellable
		Player *Player
		Item   item.Stack
	}
	// InventoryTransactionEvent is called before a player moves, drops, makes or destroys items.
	InventoryTransactionEvent struct {
		Cancellable
		Player    *Player
		Changes   []SlotChange
		Dropped   []item.Stack
		Destroyed []item.Stack // in the creative mode
	}
	// PlayerDropItemEvent is called before a player drops an item.
	PlayerDropItemEvent struct {
		Cancellable
		Player *Player
		Item   item.Stack
	}
	// PlayerPickupItemEvent is called before a player picks up an item.
	PlayerPickupItemEvent struct {
		Cancellable
		Player *Player
		Item   *DroppedItem
	}
	// PlayerPickupProjectileEvent is called before a player takes an arrow or a trident out of a block.
	PlayerPickupProjectileEvent struct {
		Cancellable
		Player     *Player
		Projectile *Projectile
		Item       item.Stack
	}
	// PlayerClickEntityEvent is called when a player clicks an entity, or hits it. Cancelling it prevents the damage and NPC.OnClick.
	PlayerClickEntityEvent struct {
		Cancellable
		Player *Player
		Entity Entity
		Attack bool
		Item   item.Stack
	}
	// PlayerShootBowEvent is called before a player shoots. The arrow may be changed.
	PlayerShootBowEvent struct {
		Cancellable
		Player *Player
		Bow    item.Stack
		Arrow  *Projectile
	}
	// ProjectileLaunchEvent is called before a projectile starts to fly.
	ProjectileLaunchEvent struct {
		Cancellable
		Projectile *Projectile
		Player     *Player // who throws it, or nil
	}
	// ProjectileHitEvent is called when a projectile has hit something: a player, a mob or a block. The other two are nil. For the
	// damage see PlayerDamageEvent and MobDamageEvent.
	ProjectileHitEvent struct {
		Projectile *Projectile
		Player     *Player
		Mob        *Mob
		Block      *BlockHit
		At         Vec3
	}
	// MobSpawnEvent is called before a new mob comes into a world.
	MobSpawnEvent struct {
		Cancellable
		Mob   *Mob
		World *World
	}
	// ItemSpawnEvent is called when an item was dropped into a world.
	ItemSpawnEvent struct{ Item *DroppedItem }
	// ItemDespawnEvent is called before an item disappears because nobody took it.
	ItemDespawnEvent struct {
		Cancellable
		Item *DroppedItem
	}
	// PacketReceiveEvent is called for every packet of a player who has logged in.
	PacketReceiveEvent struct {
		Cancellable
		Player *Player
		Packet packet.Packet
	}
	// PacketSendEvent is called for packets to a player, except for chunks.
	PacketSendEvent struct {
		Cancellable
		Player *Player
		Packet packet.Packet
	}
	// WorldLoadEvent is called when a world was opened.
	WorldLoadEvent struct{ World *World }
	// WorldUnloadEvent is called before a world is closed.
	WorldUnloadEvent struct {
		Cancellable
		World *World
	}
)
