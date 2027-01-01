package server

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"corelight/block"
	"corelight/item"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

var (
	anyRequest = []types.ItemStackRequestAction{&types.BeaconPaymentStackRequestAction{}, &types.CraftDiscPressStackRequestAction{}, &types.CraftRecipeAutoStackRequestAction{},
		&types.CraftRecipeOptionalStackRequestAction{}, &types.CraftRecipeStackRequestAction{}, &types.CraftingConsumeInputStackRequestAction{},
		&types.CraftingCreateSpecificResultStackRequestAction{}, &types.CreativeCreateStackRequestAction{}, &types.DeprecatedCraftingResultsStackRequestAction{},
		&types.DestroyStackRequestAction{}, &types.DropStackRequestAction{}, &types.GrindstoneStackRequestAction{}, &types.LabTableCombineStackRequestAction{},
		&types.LoomStackRequestAction{}, &types.MineBlockStackRequestAction{}, &types.PlaceStackRequestAction{}, &types.SwapStackRequestAction{}, &types.TakeStackRequestAction{},
		&types.PlaceIntoBundleStackRequestAction{}, &types.TakeFromBundleStackRequestAction{}}
	anyTransaction = []types.TransactionData{&types.MismatchTransactionData{}, &types.NormalTransactionData{}, &types.ReleaseItemTransactionData{},
		&types.UseItemOnEntityTransactionData{}, &types.UseItemTransactionData{}, &types.UseItemTransactionData{}, &types.UseItemTransactionData{}}
	anyPacket = []packet.Packet{&packet.PlayerAuthInputPacket{}, &packet.PlayerAuthInputPacket{}, &packet.PlayerAuthInputPacket{}, &packet.TextPacket{}, &packet.CommandRequestPacket{},
		&packet.ModalFormResponsePacket{}, &packet.InventoryTransactionPacket{}, &packet.InventoryTransactionPacket{}, &packet.InventoryTransactionPacket{}, &packet.InventoryTransactionPacket{}, &packet.MobEquipmentPacket{}, &packet.InteractPacket{},
		&packet.ContainerClosePacket{}, &packet.NetworkStackLatencyPacket{}, &packet.BlockPickRequestPacket{}, &packet.BookEditPacket{}, &packet.MapInfoRequestPacket{},
		&packet.LecternUpdatePacket{}, &packet.BlockActorDataPacket{}, &packet.PlayerActionPacket{}, &packet.PlayerActionPacket{}, &packet.AnimatePacket{}, &packet.EmotePacket{},
		&packet.ItemStackRequestPacket{}, &packet.ItemStackRequestPacket{}, &packet.RequestAbilityPacket{}, &packet.RequestChunkRadiusPacket{}, &packet.SetLocalPlayerAsInitializedPacket{},
		&packet.ResourcePackClientResponsePacket{}, &packet.ResourcePackChunkRequestPacket{}}
)

// usual are fields that only have a few values that mean something.
var usual = map[string]int{"ActionType": 3, "TriggerType": 3, "Face": 6, "HotbarSlot": 9, "Hand": 2, "Action": 28, "WindowId": 3, "Count": 3, "Type": 5, "InputMode": 5, "PlayMode": 2, "InteractionMode": 3, "ClientInteractPrediction": 2, "Status": 5, "InventorySlot": 9}

// nonsense fills packets with values that are partly likely and partly as wrong as possible.
type nonsense struct {
	*rand.Rand
	p    *Player
	last *types.BlockPosition // blocks are broken in two steps
}

func (r *nonsense) int() int64 {
	switch r.IntN(12) {
	case 0:
		return []int64{math.MaxInt64, math.MinInt64, math.MaxInt32, math.MinInt32, math.MaxUint32, math.MaxInt16, 256, 255, -128}[r.IntN(9)]
	case 1:
		return int64(r.Uint64())
	case 2:
		return r.p.id
	case 3, 4:
		return -int64(r.IntN(6))
	}
	return int64(r.IntN(40))
}

func (r *nonsense) float() float64 {
	switch r.IntN(14) {
	case 0:
		return []float64{math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat32, 1e9, -1e9}[r.IntN(6)]
	case 1, 2, 3:
		return float64(r.IntN(720) - 360)
	}
	return r.Float64()
}

func (r *nonsense) fill(v reflect.Value, deep int) {
	switch v.Interface().(type) {
	case *types.BitSet:
		b := types.NewBitSet(types.PlayerAuthInputFlags_NUMBER_OF_FLAGS)
		for range r.IntN(8) {
			b.Set(int64(r.IntN(int(types.PlayerAuthInputFlags_NUMBER_OF_FLAGS))), true)
		}
		v.Set(reflect.ValueOf(b))
		return
	case *types.BlockPosition:
		b := &types.BlockPosition{X: 4 + int64(r.IntN(9)), Y: 63 + int64(r.IntN(2)), Z: 6 + int64(r.IntN(6))}
		switch r.IntN(12) {
		case 0, 1, 2, 3, 4:
			*b = *r.last
		case 5:
			b = &types.BlockPosition{X: int64(int32(r.int())), Y: int64(int32(r.int())), Z: int64(int32(r.int()))}
		}
		*r.last = *b
		v.Set(reflect.ValueOf(b))
		return
	case types.Vector3:
		if r.IntN(4) > 0 {
			at := r.p.loc.Pos
			v.Set(reflect.ValueOf(types.Vector3{X: at.X + r.Float64() - 0.5, Y: at.Y + 1.62, Z: at.Z + r.Float64() - 0.5}))
			return
		}
	case *types.ItemStackRequestSlotInfo:
		if view := r.p.view; r.IntN(5) > 0 { // a slot that is there, mostly with the right number
			c := []int64{hotbar, pockets, cursor, ui, types.ContainerUIIds_LEVEL_ENTITY, types.ContainerUIIds_ARMOR, types.ContainerUIIds_OFFHAND,
				types.ContainerUIIds_ANVIL_INPUT, types.ContainerUIIds_CREATED_OUTPUT}[r.IntN(9)]
			slot := int64(r.IntN(54))
			if c == cursor {
				slot = 0
			}
			info := at(c, slot, 0)
			if tr, i, ok := view.locateUI(c, slot); ok && r.IntN(6) > 0 {
				info.StackId = tr.info[i].id
			}
			v.Set(reflect.ValueOf(info))
			return
		}
	case *types.CacheableNbt:
		t := nbt.NewCompound().SetString("id", "Sign").SetTag("FrontText", nbt.NewCompound().SetString("Text", r.text()))
		if r.IntN(3) == 0 {
			t = nbt.NewCompound().SetInt("FrontText", 3)
		}
		v.Set(reflect.ValueOf(types.NewCacheableNbt(t)))
		return
	case *types.ItemStack:
		if r.IntN(3) > 0 {
			v.Set(reflect.ValueOf(looseItem(r.p.Protocol(), r.p.HeldItem()).ItemStack))
			return
		}
	case *types.CommandOriginData:
		v.Set(reflect.ValueOf(&types.CommandOriginData{Type: types.CommandOriginData_ORIGIN_PLAYER, RequestId: r.text()}))
		return
	case *types.DeprecatedCraftingResultsStackRequestAction, packet.Header:
		return
	}
	switch v.Kind() {
	case reflect.Int64, reflect.Int, reflect.Int32:
		v.SetInt(r.int())
	case reflect.Float64, reflect.Float32:
		v.SetFloat(r.float())
	case reflect.Bool:
		v.SetBool(r.IntN(2) == 0)
	case reflect.String:
		v.SetString(r.text())
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Field(i)
			if !f.CanSet() {
				continue
			}
			r.fill(f, deep+1)
			if n := v.Type().Field(i).Name; n == "SourceType" {
				f.SetInt([]int64{types.NetworkInventoryAction_SOURCE_CONTAINER, types.NetworkInventoryAction_SOURCE_WORLD, types.NetworkInventoryAction_SOURCE_CREATIVE}[r.IntN(3)])
			} else if f.Type() == reflect.TypeFor[any]() {
				f.Set(reflect.ValueOf([]any{true, 1.5}[r.IntN(2)]))
			} else if most, ok := usual[v.Type().Field(i).Name]; ok && f.Kind() == reflect.Int64 && r.IntN(8) > 0 {
				f.SetInt(int64(r.IntN(most)))
			}
		}
	case reflect.Pointer:
		if r.IntN(60) > 0 && deep < 12 {
			v.Set(reflect.New(v.Type().Elem()))
			r.fill(v.Elem(), deep+1)
		}
	case reflect.Slice:
		n := r.IntN(5)
		s := reflect.MakeSlice(v.Type(), n, n)
		for i := range n {
			r.fill(s.Index(i), deep+1)
		}
		v.Set(s)
	case reflect.Interface:
		switch v.Type() {
		case reflect.TypeFor[types.ItemStackRequestAction]():
			r.one(v, reflect.ValueOf(anyRequest[r.IntN(len(anyRequest))]), deep)
		case reflect.TypeFor[types.TransactionData]():
			r.one(v, reflect.ValueOf(anyTransaction[r.IntN(len(anyTransaction))]), deep)
		default:
			if v.NumMethod() == 0 {
				v.Set(reflect.ValueOf([]any{true, false, 1.5}[r.IntN(3)]))
			}
		}
	}
}

func (r *nonsense) one(v, like reflect.Value, deep int) {
	n := reflect.New(like.Type().Elem())
	r.fill(n.Elem(), deep+1)
	v.Set(n)
}

// real is a packet as the game sends it, for a block that is there.
func (r *nonsense) real() packet.Packet {
	p := r.p
	at := &types.BlockPosition{X: 5 + int64(r.IntN(8)), Y: 64 - int64(r.IntN(5)/4), Z: 10 + int64(r.IntN(2))}
	held := looseItem(p.Protocol(), p.HeldItem())
	switch r.IntN(6) {
	case 0:
		return &packet.PlayerActionPacket{ActorRuntimeId: p.id, Action: types.PlayerAction_START_BREAK, BlockPosition: at, ResultPosition: at, Face: 1}
	case 1:
		return &packet.InteractPacket{Action: packet.InteractPacket_ACTION_OPEN_INVENTORY, TargetActorRuntimeId: p.id}
	case 2:
		return packet.ContainerClosePacket_Create(p.view.window, 0, false)
	case 3:
		return &packet.MobEquipmentPacket{ActorRuntimeId: p.id, Item: held, InventorySlot: int64(r.IntN(9)), HotbarSlot: int64(r.IntN(9))}
	}
	return &packet.InventoryTransactionPacket{TrData: &types.UseItemTransactionData{ActionType: int64(r.IntN(5) / 2), TriggerType: types.TriggerType_PLAYER_INPUT, BlockPosition: at, Face: int64(r.IntN(6)),
		HotbarSlot: int64(p.held), ItemInHand: held, PlayerPosition: offset(p.loc.Pos), ClickPosition: Vec3{X: r.Float64(), Y: r.Float64(), Z: r.Float64()}}}
}

func (r *nonsense) text() string {
	return []string{"", "hello", "/", "/help", "/list 1 2 3", "§", "\x00\xff\xfe", "[]", "[1,2", "null\n", "{\"a\":[[[[", "%s%d", strings.Repeat("x", 3000), strings.Repeat("🙂", 200), "@a", "\"", "سلام"}[r.IntN(17)]
}

// TestChaosPackets has a player send packets that are valid, strange and broken. Nothing may crash, take long or make items.
func TestChaosPackets(t *testing.T) {
	seeds, rounds := 2, 6000
	if n, err := strconv.Atoi(os.Getenv("CORELIGHT_CHAOS")); err == nil {
		seeds, rounds = n, 60000
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			chaosPackets(t, uint64(seed), rounds, []int64{766, 589, 2259, 1001, 685, 844}[seed%6])
		})
	}
}

func chaosPackets(t *testing.T, seed uint64, rounds int, proto int64) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	var p *Player
	lay := func() {
		field(p)
		for i, n := range []string{"chest", "anvil", "furnace", "lectern", "crafting_table", "standing_sign", "jukebox", "enchanting_table"} {
			if at := pos(5+int32(i), 64, 11); w.Block(at) == block.Air() {
				w.SetBlock(at, block.Of(n))
			}
			w.SetBlock(pos(5+int32(i), 64, 10), block.Of("short_grass")) // breaks at once
		}
	}
	fresh := func() *Player {
		w.Wait(func() {
			p = ghost(s, proto, nil)
			p.mode = Survival
			for i, n := range []string{"diamond", "writable_book", "dirt", "bow", "arrow", "oak_sign", "chest", "bucket", "diamond_pickaxe", "ender_pearl", "frame", "bread", "fishing_rod"} {
				p.inv.SetItem(i, item.Must(n, 1))
			}
			p.inv.SetItem(0, item.Must("diamond", 40))
			p.inv.SetItem(20, item.Must("diamond", 9))
			lay()
		})
		return p
	}
	fresh()
	r := &nonsense{Rand: rand.New(rand.NewPCG(seed, 7)), p: p, last: &types.BlockPosition{X: 8, Y: 64, Z: 10}}
	handled, broken, gone := 0, 0, 0
	did := map[string]int{} // what came of it
	s.defaultWorld.Wait(func() {
		x := &Context{Server: s}
		On(x, Normal, func(*BlockBreakEvent) { did["broken"]++ })
		On(x, Normal, func(*BlockPlaceEvent) { did["placed"]++ })
		On(x, Normal, func(*InventoryOpenEvent) { did["opened"]++ })
		On(x, Normal, func(*PlayerChatEvent) { did["said"]++ })
		On(x, Normal, func(e *PacketSendEvent) {
			if r, ok := e.Packet.(*packet.ItemStackResponsePacket); ok {
				for _, r := range r.Responses {
					did[fmt.Sprint("request ", r.Result)]++
				}
			}
		})
	})
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	heap := memory.HeapAlloc
	diamonds := func() (n int) {
		for _, inv := range append([]*Inventory{p.inv, p.armor, p.offHand}, p.hands()...) {
			n += inv.Count(item.Must("diamond", 1))
		}
		for _, c := range w.chunks {
			for _, b := range c.boxes {
				n += b.Count(item.Must("diamond", 1))
			}
		}
		for d := range w.items() {
			if d.stack.Name == "minecraft:diamond" {
				n += d.stack.Count
			}
		}
		return n
	}
	for i := range rounds {
		w.Wait(func() {
			if i%200 == 0 { // back to where there is something to do
				p.SetHealth(20)
				lay()
			}
			pk := reflect.New(reflect.TypeOf(anyPacket[r.IntN(len(anyPacket))]).Elem())
			if r.IntN(3) == 0 {
				pk = reflect.ValueOf(r.real())
			} else {
				r.fill(pk.Elem(), 0)
			}
			out := protocol.NewWriter()
			if err := packet.Encode(out, pk.Interface().(packet.Packet), proto); err != nil {
				did["can't be written"]++
				return
			}
			b := []byte(out.Bytes())
			if r.IntN(3) == 0 && len(b) > 2 {
				for range 1 + r.IntN(4) {
					switch j := 2 + r.IntN(len(b)-2+1); r.IntN(3) {
					case 0:
						b = append(b[:j:j], append([]byte{byte(r.Uint32())}, b[j:]...)...)
					case 1:
						b = b[:j:j]
					default:
						if j < len(b) {
							b[j] = byte(r.Uint32())
						}
					}
					if len(b) < 3 {
						break
					}
				}
			}
			was := diamonds()
			began := time.Now()
			defer func() {
				if x := recover(); x != nil {
					t.Errorf("seed %d, round %d: %v\n%T %+v\n%x\n%s", seed, i, x, pk.Interface(), pk.Elem().Interface(), b, stack())
				}
			}()
			got, err := packet.Decode(b, proto, true)
			if err != nil {
				broken++
			}
			if got != nil {
				handled++
				if p.arriving != nil {
					did["while on the way"]++
				}
				if _, ok := got.(*packet.PlayerAuthInputPacket); ok {
					did["moved"]++
				}
				p.handle(got)
			}
			if r.IntN(10) == 0 {
				w.ticks(1)
			}
			if now := diamonds(); now > was {
				t.Errorf("seed %d, round %d: %d diamonds became %d\n%+v", seed, i, was, now, got)
			}
			if d := time.Since(began); d > 2*time.Second {
				t.Errorf("seed %d, round %d: %T took %v", seed, i, got, d)
			}
		})
		if t.Failed() {
			return
		}
		select {
		case <-p.conn.Done():
		default:
			if !p.closed.Load() && p.Alive() {
				continue
			}
		}
		gone++
		w.Wait(func() {
			forget(p)
			sweep(w)
			for _, c := range w.chunks { // the next one gets the same things again
				for _, b := range c.boxes {
					b.Clear()
				}
			}
		})
		fresh()
		r.p = p
	}
	runtime.GC()
	runtime.ReadMemStats(&memory)
	t.Logf("protocol %d: %d handled, %d broken, %d players thrown out or dead, %d MB more; %v", proto, handled, broken, gone, (int64(memory.HeapAlloc)-int64(heap))>>20, did)
	if handled < rounds/3 || broken < rounds/50 || did["broken"] == 0 || did["placed"] == 0 || did["opened"] == 0 || did["request 0"] == 0 {
		t.Error("too few to say anything")
	}
}
