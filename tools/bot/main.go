// Command bot joins the server like a player, once per game version, and checks what it gets.
//
// It uses gophertunnel and legacy-version, which know nothing of our own protocol code, so mistakes there show up.
// It still doesn't prove that the real game is happy.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

var (
	addr    = flag.String("addr", "127.0.0.1:19150", "server address")
	nether  = flag.Bool("nethernet", false, "join over NetherNet instead of RakNet; the server needs xbox-auth=off")
	only    = flag.String("versions", "", "comma separated game versions, empty for all")
	stay    = flag.Duration("stay", 10*time.Second, "how long each bot stays")
	expect  = flag.String("expect", "", "comma separated blocks that must be on the map")
	packs   = flag.Int("packs", 0, "how many resource packs the server must send")
	command = flag.String("command", "", "a command to run instead of /list")
	script  = flag.String("script", "", "commands to run one after the other, with ; between. \"break\" breaks the block below")
	walk    = flag.Bool("walk", true, "walk around")
	things  = flag.Bool("items", false, "test the inventory; the bots need the permission for /give and /clear")
	builds  = flag.Bool("blocks", false, "test placing, breaking and chests in a flat world; needs -stay 22s and the same permissions")
	fights  = flag.Bool("fight", false, "test health, death, effects and food in a flat world; needs -stay 26s and the same permissions")
	lives   = flag.Bool("entities", false, "test mobs, NPCs, arrows and experience in a flat world; needs -stay 20s and the same permissions")
	makes   = flag.Bool("craft", false, "test crafting, a furnace, an anvil and other tables in a flat world; needs -stay 26s and the same permissions")
	nature  = flag.Bool("world", false, "test water, pots, frames, bone meal, sand and TNT in a flat world; needs -stay 20s and the same permissions")
	little  = flag.Bool("small", false, "test a book, a beacon, a painting, a rocket, a map and sleeping in a flat world; needs -stay 26s and the same permissions")
	addons  = flag.Bool("plugins", false, "test custom blocks and items and a chest menu in a flat world with the example plugins; needs -stay 24s and the same permissions")
	enemy   = flag.String("foe", "", "with -fight: the game version of the opponents, empty for the same one. A proxy takes two new bots without an account for one player")
	saved   = flag.Bool("saved", false, "with -items: the inventory of the last time must be there")
	tour    = flag.String("tour", "", "comma separated worlds between which the bots go all the time; they need the permission for /world")
	copies  = flag.Int("copies", 1, "how many bots of each version")
	dump    = flag.Bool("dump", false, "print the first packets")
	verbose = flag.Bool("texts", false, "print the messages the bots get")
)

func main() {
	flag.Parse()
	var protos []minecraft.Protocol
	for _, p := range append([]minecraft.Protocol{minecraft.DefaultProtocol}, older()...) {
		if *only == "" || strings.Contains(","+*only+",", ","+p.Ver()+",") {
			protos = append(protos, p)
		}
	}
	if *addons {
		learnCustoms(protos)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	if *copies > 1 {
		var more []minecraft.Protocol
		for range *copies {
			more = append(more, protos...)
		}
		protos = more
	}
	for i, p := range protos {
		wg.Go(func() {
			name := fmt.Sprintf("Bot%d", p.ID())
			if *copies > 1 {
				name += fmt.Sprintf("x%d", i)
			}
			b := &bot{proto: p, name: name, blocks: map[string]int{}, seen: map[string]bool{}, counts: map[string]int{},
				items: items{requests: map[int32]bool{}, dropped: map[uint64]protocol.ItemStack{}, where: map[uint64]mgl32.Vec3{}, others: map[string]int{}},
				build: blockTest{x: int32(i) * 10, z: max(0, p.ID()-2200), window: -1, world: map[protocol.BlockPos]string{}, updates: map[protocol.BlockPos]int{}}}
			if *fights {
				x, z := int32(i)*12, max(0, p.ID()-2200)
				theirs := p
				for _, o := range append([]minecraft.Protocol{minecraft.DefaultProtocol}, older()...) {
					if o.Ver() == *enemy {
						theirs = o
					}
				}
				foe := &bot{proto: theirs, name: fmt.Sprintf("Foe%d", p.ID()), blocks: map[string]int{}, seen: map[string]bool{}, counts: map[string]int{},
					items: items{requests: map[int32]bool{}, dropped: map[uint64]protocol.ItemStack{}, where: map[uint64]mgl32.Vec3{}, others: map[string]int{}}}
				b.fight, foe.fight = newFight(x, z), newFight(x, z)
				b.fight.foe = foe
				done := make(chan struct{})
				go func() {
					defer close(done)
					if err := foe.run(len(protos)); err != nil {
						fmt.Printf("     the foe of %s: %v\n", p.Ver(), err)
					}
				}()
				defer func() { <-done }()
			}
			b.nature.tiles = map[protocol.BlockPos]map[string]any{}
			b.crafts.ui = map[byte]protocol.ItemInstance{}
			b.living = newEntities(24+int32(i)*12, max(0, p.ID()-2200))
			if *nature || *little {
				b.build.x = int32(i) * 24
				b.living = newEntities(b.build.x, b.build.z)
			}
			err := b.run(len(protos))
			mu.Lock()
			defer mu.Unlock()
			status := "ok  "
			if err != nil {
				failed++
				status = "FAIL"
			}
			fmt.Printf("%s %-9s (%d): %s", status, p.Ver(), p.ID(), b.summary())
			if err != nil {
				fmt.Printf(" | %v", err)
			}
			fmt.Println()
		})
	}
	wg.Wait()
	if failed > 0 {
		os.Exit(1)
	}
}

// dialing keeps the bots from connecting at the same time: go-raknet then writes to one map from several goroutines.
var dialing sync.Mutex

type bot struct {
	proto   minecraft.Protocol
	name    string
	conn    *minecraft.Conn
	offered int
	blocks  map[string]int
	seen    map[string]bool // other players
	counts  map[string]int
	texts   []string
	at      mgl32.Vec3 // where the server put the bot last
	mu      sync.Mutex // for items
	items   items
	build   blockTest
	fight   fightTest
	trip    trip
	living  entityTest
	crafts  craftTest
	nature  worldTest
	smalls  smallTest
	goods   protocol.ItemInstance // the first slot of a menu
	thrown  float32               // the fastest speed upwards that the server gave the bot
}

func (b *bot) report(format string, a ...any) {
	if *script != "" {
		fmt.Printf("     %s: %s\n", b.proto.Ver(), fmt.Sprintf(format, a...))
	}
}

func (b *bot) summary() string {
	top := slices.SortedFunc(maps.Keys(b.blocks), func(x, y string) int { return b.blocks[y] - b.blocks[x] })
	inv := ""
	if *things {
		inv = fmt.Sprintf(" creative=%d answers=%d dropped=%d taken=%d", b.items.menuSize, b.items.answers, len(b.items.dropped), b.items.taken)
	}
	return fmt.Sprintf("packs=%d chunks=%d tiles=%d players=%d moves=%d commands=%d texts=%d forms=%d kinds=%d top=%v", b.offered, b.counts["chunk"], b.counts["tile"],
		len(b.seen), b.counts["move"], b.counts["command"], len(b.texts), b.counts["form"], len(top), top[:min(4, len(top))]) + inv
}

func (b *bot) run(others int) error {
	p := b.proto
	dialing.Lock()
	dialer := minecraft.Dialer{
		Protocol: p,
		// A proxy tells players apart by their XUID.
		IdentityData: login.IdentityData{DisplayName: b.name, XUID: fmt.Sprintf("25354%011d", uuid.NewMD5(uuid.Nil, []byte(b.name)).ID()), Identity: uuid.NewMD5(uuid.Nil, []byte(b.name)).String()},
		DownloadResourcePack: func(uuid.UUID, string, int, int) bool {
			b.offered++
			return true
		},
		ErrorLog: slog.New(slog.NewTextHandler(os.Stdout, nil)),
		PacketFunc: func(h packet.Header, payload []byte, src, dst net.Addr) {
			if *dump && b.counts["dump"] < 60 {
				b.counts["dump"]++
				fmt.Printf("     %s: %s -> %s: packet %d, %d bytes\n", b.proto.Ver(), src, dst, h.PacketID, len(payload))
			}
		},
		EnableLegacyAuth: p.ID() < 818,
	}
	conn, err := b.dial(dialer)
	dialing.Unlock()
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	b.conn = conn
	b.at = conn.GameData().PlayerPosition
	defer conn.Close()
	if err := conn.DoSpawnTimeout(20 * time.Second); err != nil {
		return fmt.Errorf("spawn: %w", err)
	}
	stop := make(chan struct{})
	var writer sync.WaitGroup
	writer.Go(func() { b.act(stop) })
	defer writer.Wait()
	defer close(stop)
	end := time.Now().Add(*stay)
	_ = conn.SetReadDeadline(end)
	for {
		pk, err := conn.ReadPacket()
		if err != nil {
			if time.Now().Before(end.Add(-100 * time.Millisecond)) {
				return fmt.Errorf("dropped early: %w", err)
			}
			break
		}
		if err := b.handle(pk); err != nil {
			return err
		}
	}
	if b.counts["chunk"] == 0 {
		return errors.New("no chunks")
	}
	for name := range strings.SplitSeq(*expect, ",") {
		if name != "" && b.blocks[name] == 0 {
			return fmt.Errorf("no %s on the map", name)
		}
	}
	if b.offered < *packs {
		return errors.New("too few resource packs")
	}
	if b.counts["command"] == 0 {
		return errors.New("the server's commands didn't come")
	}
	if *tour != "" {
		return b.checkTour()
	}
	if *things {
		if err := b.checkItems(others); err != nil {
			return err
		}
	}
	if *fights {
		return b.checkFight()
	}
	if *addons {
		return b.checkPlugins()
	}
	if *builds {
		return b.checkBlocks()
	}
	if *lives {
		return b.checkEntities()
	}
	if *nature || *little {
		return b.checkWorld()
	}
	if *makes {
		return b.checkCraft()
	}
	if *script == "" && len(b.texts) == 0 {
		return errors.New("no message came")
	}
	if others > 1 && *walk && *script == "" && (len(b.seen) == 0 || b.counts["move"] == 0) {
		return errors.New("no other player was seen moving")
	}
	return nil
}

// act walks in a circle, chats and runs a command.
func (b *bot) act(stop chan struct{}) {
	start := b.conn.GameData().PlayerPosition
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	steps := strings.Split(*script, ";")
	pos := start
	for i := uint64(0); ; i++ {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if *fights {
			_ = b.conn.WritePacket(b.actFight(i))
			continue
		}
		if *addons {
			_ = b.conn.WritePacket(b.actPlugins(i))
			continue
		}
		if *builds {
			_ = b.conn.WritePacket(b.actBlocks(i))
			continue
		}
		if *little {
			_ = b.conn.WritePacket(b.actSmall(i))
			continue
		}
		if *nature {
			_ = b.conn.WritePacket(b.actWorld(i))
			continue
		}
		if *makes {
			_ = b.conn.WritePacket(b.actCraft(i))
			continue
		}
		if *lives {
			_ = b.conn.WritePacket(b.actEntities(i))
			continue
		}
		if *tour != "" {
			b.actTour(i)
			continue
		}
		if *script != "" && i >= 40 && i%30 == 0 && len(steps) > 0 {
			step := steps[0]
			steps = steps[1:]
			b.report("step %s", step)
			if step == "break" {
				at := protocol.BlockPos{int32(math.Floor(float64(b.at.X()))), int32(math.Floor(float64(b.at.Y()-1.62))) - 1, int32(math.Floor(float64(b.at.Z())))}
				_ = b.conn.WritePacket(b.input(b.at, 0, i, protocol.PlayerBlockAction{Action: protocol.PlayerActionStartBreak, BlockPos: at, Face: 1}))
			} else {
				_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: step, CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
			}
			continue
		}
		if *walk {
			angle := float32(i) * 0.02
			pos = start.Add(mgl32.Vec3{4 * (mgl32.Rotate2D(angle).Mul2x1(mgl32.Vec2{1, 0}).X() - 1), 0, 4 * mgl32.Rotate2D(angle).Mul2x1(mgl32.Vec2{1, 0}).Y()})
			_ = b.conn.WritePacket(b.input(pos, float32(i%360), i))
		}
		if *things && i >= 160 && i%20 == 0 && i < 400 {
			b.actItems(int(i-160) / 20)
		}
		if *script != "" {
			continue
		}
		switch i {
		case 40:
			cmd := *command
			if cmd == "" {
				cmd = "/list"
			}
			_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: cmd, CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
		case 60:
			_ = b.conn.WritePacket(&packet.Text{TextType: packet.TextTypeChat, SourceName: b.name, Message: "hello from " + b.proto.Ver()})
		case 80:
			_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: "/info", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
		}
	}
}

func (b *bot) handle(pk packet.Packet) error {
	b.handleTravel(pk)
	if *addons {
		b.handlePlugins(pk)
	}
	if *builds {
		b.handleBlocks(pk)
	}
	if *fights {
		b.handleFight(pk)
	}
	if *lives {
		b.handleEntities(pk)
	}
	if *makes {
		b.handleCraft(pk)
	}
	if *nature {
		b.handleWorld(pk)
	}
	if *little {
		b.handleSmall(pk)
	}
	if *addons || *nature || *little || *things || *builds || *fights || *lives || *makes {
		b.handleItems(pk)
	}
	switch pk := pk.(type) {
	case *packet.LevelChunk:
		b.counts["chunk"]++
		if err := b.chunk(pk); err != nil {
			return fmt.Errorf("chunk %v: %w", pk.Position, err)
		}
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == b.conn.GameData().EntityRuntimeID {
			b.at = pk.Position
			b.report("moved to %.1f %.1f %.1f", pk.Position.X(), pk.Position.Y(), pk.Position.Z())
		}
	case *packet.UpdateBlock:
		name, _ := b.blockName(pk.NewBlockRuntimeID)
		b.report("block %v is %s", pk.Position, name)
	case *packet.SetPlayerGameType:
		b.report("game mode %d", pk.GameType)
	case *packet.UpdateAbilities:
		b.report("abilities %b of %b", pk.AbilityData.Layers[0].Values, pk.AbilityData.Layers[0].Abilities)
	case *packet.NetworkChunkPublisherUpdate:
		b.report("chunks around %v; %d so far, kinds %d", pk.Position, b.counts["chunk"], len(b.blocks))
	case *packet.AddPlayer:
		b.seen[pk.Username] = true
	case *packet.MoveActorAbsolute:
		b.counts["move"]++
	case *packet.AvailableCommands:
		b.counts["command"] = len(pk.Commands)
	case *packet.Text:
		b.texts = append(b.texts, pk.Message)
		if *verbose || *script != "" {
			fmt.Printf("     %s: %q\n", b.proto.Ver(), pk.Message)
		}
	case *packet.ModalFormRequest:
		b.counts["form"]++
		_ = b.conn.WritePacket(&packet.ModalFormResponse{FormID: pk.FormID, ResponseData: protocol.Option([]byte("0\n"))})
	case *packet.Disconnect:
		return fmt.Errorf("kicked: %v", pk.Message)
	}
	return nil
}

func (b *bot) chunk(pk *packet.LevelChunk) error {
	buf := bytes.NewBuffer(pk.RawPayload)
	for i := range pk.SubChunkCount {
		head := buf.Next(2)
		if len(head) != 2 || head[0] != 8 && head[0] != 9 {
			return fmt.Errorf("cube %d starts with %v", i, head)
		}
		if head[0] == 9 {
			buf.Next(1)
		}
		for range head[1] {
			ids, err := layer(buf)
			if err != nil {
				return fmt.Errorf("cube %d: %w", i, err)
			}
			for _, id := range ids {
				name, ok := b.blockName(uint32(id))
				if !ok {
					return fmt.Errorf("cube %d: unknown block number %d", i, id)
				}
				b.blocks[name]++
			}
		}
	}
	height := 24
	if pk.Dimension == packet.DimensionNether {
		height = 8
	}
	for i := range height {
		if _, err := layer(buf); err != nil {
			return fmt.Errorf("biomes %d: %w", i, err)
		}
	}
	if n, err := buf.ReadByte(); err != nil || n != 0 {
		return fmt.Errorf("border blocks: %d %v", n, err)
	}
	dec := nbt.NewDecoderWithEncoding(buf, nbt.NetworkLittleEndian)
	for buf.Len() > 0 {
		var tile map[string]any
		if err := dec.Decode(&tile); err != nil {
			return fmt.Errorf("tile: %w", err)
		}
		if _, ok := tile["id"]; !ok {
			return fmt.Errorf("tile without id: %v", tile)
		}
		b.counts["tile"]++
	}
	return nil
}

// layer reads a paletted storage and returns its palette. It checks that every block points into the palette.
func layer(buf *bytes.Buffer) ([]int32, error) {
	h, err := buf.ReadByte()
	if err != nil {
		return nil, err
	}
	if h&1 == 0 {
		return nil, fmt.Errorf("header %d isn't for the network", h)
	}
	bits := int(h >> 1)
	if bits > 16 {
		return nil, fmt.Errorf("%d bits per block", bits)
	}
	var words []byte
	size := int32(1)
	if bits > 0 {
		per := 32 / bits
		words = buf.Next((4096 + per - 1) / per * 4)
		if err := protocol.Varint32(buf, &size); err != nil {
			return nil, err
		}
	}
	if size < 1 || size > 4096 {
		return nil, fmt.Errorf("palette of %d", size)
	}
	ids := make([]int32, size)
	for i := range ids {
		if err := protocol.Varint32(buf, &ids[i]); err != nil {
			return nil, err
		}
	}
	if bits > 0 {
		per, mask := 32/bits, uint32(1)<<bits-1
		for i := range 4096 {
			w := i / per * 4
			if w+4 > len(words) {
				return nil, io.ErrUnexpectedEOF
			}
			if v := binary.LittleEndian.Uint32(words[w:]) >> (i % per * bits) & mask; int32(v) >= size {
				return nil, fmt.Errorf("block points outside the palette (%d of %d)", v, size)
			}
		}
	}
	return ids, nil
}
