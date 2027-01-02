package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"corelight/network"
	"corelight/redis"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"gopkg.in/yaml.v3"
)

// Config holds the settings. The first part is in server.properties, the second in corelight.yml.
type Config struct {
	Motd              string
	SubMotd           string
	IP                string
	Port              int
	MaxPlayers        int
	Whitelist         bool
	GameMode          GameMode
	ForceGameMode     bool
	Difficulty        int
	PvP               bool
	LevelName         string
	LevelType         string
	GeneratorSettings string
	LevelSeed         int64
	ViewDistance      int
	XboxAuth          bool
	Protocols         network.Protocols // that may join; empty is all

	Worlds               []string `yaml:"worlds"`
	ReadOnlyWorlds       []string `yaml:"read-only-worlds"`
	Proxies              []string `yaml:"proxies"`
	Transports           []string `yaml:"transports"`
	Encryption           bool     `yaml:"encryption"`
	CompressionLevel     int      `yaml:"compression-level"`
	CompressionThreshold int      `yaml:"compression-threshold"`
	ChunksPerTick        int      `yaml:"chunks-per-tick"`
	MovesPerTick         int      `yaml:"moves-per-tick"`
	AutosaveMinutes      int      `yaml:"autosave-minutes"`
	SavePlayerData       bool     `yaml:"save-player-data"`
	DisabledPlugins      []string `yaml:"disabled-plugins"`
	Debug                bool     `yaml:"debug"`

	// Plugins are the limits of plugins that are WebAssembly modules.
	Plugins struct {
		Memory   memorySize `yaml:"memory"`
		Call     int        `yaml:"call-ms"`
		Start    int        `yaml:"start-seconds"`
		Restarts int        `yaml:"restarts"`
	} `yaml:"plugins"`

	Performance struct {
		CPU     autoNumber    `yaml:"cpu"`
		Memory  memorySize    `yaml:"memory"`
		Workers workerNumbers `yaml:"workers"`
		Queues  struct {
			Async       autoNumber `yaml:"async"`
			ChunkWrites autoNumber `yaml:"chunk-writes"`
			SlowPlayer  memorySize `yaml:"slow-player"`
			SlowPlayers memorySize `yaml:"slow-players"`
		} `yaml:"queues"`
	} `yaml:"performance"`

	Ticking struct {
		Worlds []string `yaml:"worlds"`
		Radius int      `yaml:"radius"`
		Blocks int      `yaml:"blocks-per-subchunk"`
		Not    []string `yaml:"disabled-blocks"`
	} `yaml:"chunk-ticking"`

	NetherNet struct {
		Port        int      `yaml:"port"`
		UDPPorts    string   `yaml:"udp-ports"`
		Addresses   []string `yaml:"addresses"`
		Certificate string   `yaml:"certificate"`
		Key         string   `yaml:"key"`

		minPort, maxPort uint16
	} `yaml:"nethernet"`

	MySQL MySQLConfig   `yaml:"mysql"`
	Redis redis.Options `yaml:"redis"`

	notes []string // for the log
}

const defaultProperties = `# CoreLight server settings.
# The name in the server list.
motd=CoreLight
# The second line, which the game shows for servers in the same network and in some lists.
sub-motd=CoreLight
server-ip=0.0.0.0
server-port=19132
max-players=100
white-list=off
# How new players play: survival, creative, adventure or spectator.
gamemode=survival
# on: everyone gets this game mode at every login. off: players keep the one that they had.
force-gamemode=off
difficulty=2
# Players can hurt each other.
pvp=on
# The folder of the first world, in "worlds". If it doesn't exist, it's made with the type below: normal, flat, void or nether.
level-name=world
level-type=flat
generator-settings=
level-seed=
view-distance=8
# The versions of Minecraft that may join, as protocol numbers. all is every version that this software supports.
# One version: protocol=766    A range: protocol=766-975    This one and everything newer: protocol=766-    Several: protocol=766,975
# For example, 766 is Minecraft 1.21.50, 800 is 1.21.80, 975 is 1.26.20 and 2259 is 1.26.70, so 766-975 lets 1.21.50 to 1.26.20 in.
# All numbers are in docs/02-settings.md.
protocol=all
# Only players who are signed in to Xbox may join. Turn it off only behind a proxy that checks this itself.
xbox-auth=on
`

const defaultYAML = `# More worlds to load at the start (folders in "worlds").
worlds: []
# Worlds whose changes are forgotten when they are closed, such as lobbies and the maps of small games.
read-only-worlds: []
# Addresses of WaterdogPE proxies in front of this server, for example [127.0.0.1].
# Their word on a player's real IP and Xbox number is taken, so put nothing else here.
proxies: []
# The ways to connect. raknet works for all versions. nethernet is the newer way, which the newest games try first.
# [raknet, nethernet] allows both. Behind WaterdogPE raknet is enough; a new WaterdogPE takes nethernet by itself if it's on.
transports: [raknet]
nethernet:
  # The TCP port where the game asks how to connect. 0 is the same number as server-port; players' games ask on the port they typed in.
  port: 0
  # The UDP port to play over, or several such as 20000-20999. Empty is the number after server-port.
  # Both this and the TCP port must be open at the hosting provider.
  udp-ports: ""
  # The public IP, if the server is behind a router and doesn't know it itself.
  addresses: []
  # PEM files for HTTPS. Without them the game may ask players whether they trust the server.
  certificate: ""
  key: ""
# Encrypts the connection. It isn't needed behind a proxy on the same machine or network.
encryption: true
# 1 is fast, 9 is small. Batches smaller than the threshold (in bytes) aren't compressed.
compression-level: 1
compression-threshold: 256
# How many chunks each player gets per tick (there are 20 ticks in a second).
chunks-per-tick: 4
# How many movements per tick a player gets on average before those that are farther away are sent less often. This matters
# where hundreds of players are close together. Less saves CPU and bandwidth, more is smoother.
moves-per-tick: 150
# 0 turns saving at intervals off; the worlds are always saved when the server stops.
autosave-minutes: 5
save-player-data: true
disabled-plugins: []
# What each WebAssembly plugin may use. One that needs more is stopped, and the server goes on. Plugins that are built into the
# server have no limits.
plugins:
  # The memory: 128M, 1G, ...
  memory: 128M
  # How long one event or command may take, in milliseconds. A tick has 50, so good plugins need much less.
  call-ms: 1000
  # How long starting and stopping may take, in seconds.
  start-seconds: 30
  # How often a plugin that has crashed is started again within ten minutes. 0 leaves it off.
  restarts: 3
# What the server may use. auto fits itself to the CPUs and the memory that there really are, also in a container, and is best for
# almost everyone. The server works with one CPU as well; none of the numbers below reserves a CPU for anything.
performance:
  # How many logical CPUs may work at the same time. auto uses up to 4 within the system and container limits.
  cpu: auto
  # Soft memory budget: 2048M, 2G or 50% of total memory. auto takes half the memory available at startup,
  # between 256M and 2G, including in containers. GOMAXPROCS and GOMEMLIMIT override the respective auto defaults.
  # When it becomes tight, unused chunks are dropped sooner, then players see less far, and at last no more players can join.
  # Nothing is lost and nobody is thrown out for it. What is needed at the least can still be more than the limit.
  memory: auto
  # How much background work may go on at the same time. It shares the CPUs above with the worlds, and ticks go first.
  workers:
    # Making and encoding chunks. auto is three quarters of the CPUs, at least 2.
    chunks: auto
    # Long calculations of plugins (Compute). auto is half of the CPUs, at least 1.
    calculations: auto
    # Reading and writing files, which mostly waits for the disk. auto is from 2 to 8.
    files: auto
  # What may wait. If a queue is full, the work stays where it is and goes on later; only players who are too slow must leave.
  queues:
    # How much Async work of plugins may go on at the same time, such as waiting for a database. auto is 1024.
    async: auto
    # How many chunks of a world may wait for the disk. The others stay in memory until then. auto is 512.
    chunk-writes: auto
    # How much may wait for one player with a bad connection, and for all of them together. auto is up to 64M and 512M, and less
    # if there's little memory.
    slow-player: auto
    slow-players: auto
# Databases for plugins that need one. Leave user or host empty if you have none.
mysql:
  host: 127.0.0.1
  port: 3306
  user: ""
  password: ""
  database: ""
  # true if the database is reached over the internet
  tls: false
  max-connections: 8
redis:
  host: ""
  port: 6379
  user: ""
  password: ""
  database: 0
  tls: false
  max-connections: 8
# What happens to blocks by itself: plants grow, grass spreads, leaves fall, ice melts, farmland dries out.
chunk-ticking:
  # The worlds in which this happens, for example [survival, farm], or ["*"] for all. Finished maps are better left out:
  # their fields without water would turn into dirt. "/world grow <world> on" turns it on until the server stops.
  worlds: []
  # How many chunks around each player this happens.
  radius: 3
  # How many random blocks of each 16x16x16 cube get a chance in every tick. More is faster, 0 turns it all off.
  blocks-per-subchunk: 3
  # Blocks that should stay as they are, for example [grass_block].
  disabled-blocks: []
# Writes more to the log.
debug: false
`

func fileOr(path, def string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte(def), 0o644)
		}
		b = []byte(def)
	}
	return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), err // some editors put that in front
}

func loadConfig(path string) (Config, error) {
	c := Config{Encryption: true, CompressionLevel: 1, CompressionThreshold: 256, ChunksPerTick: 4, MovesPerTick: 150, AutosaveMinutes: 5, SavePlayerData: true, Transports: []string{"raknet"}}
	c.Ticking.Radius, c.Ticking.Blocks = 3, 3
	c.Plugins.Memory, c.Plugins.Call, c.Plugins.Start, c.Plugins.Restarts = memorySize{bytes: 128 << 20}, 1000, 30, 3
	b, err := fileOr(filepath.Join(path, "server.properties"), defaultProperties)
	if err != nil {
		return c, err
	}
	addProperties(filepath.Join(path, "server.properties"), b)
	props := map[string]string{}
	for _, src := range []string{defaultProperties, string(b)} { // what's missing keeps its default
		sc := bufio.NewScanner(strings.NewReader(src))
		for sc.Scan() {
			if k, v, ok := strings.Cut(sc.Text(), "="); ok && !strings.HasPrefix(k, "#") {
				props[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	var bad error
	number := func(k string, lo, hi int) int {
		n, err := strconv.Atoi(props[k])
		if err != nil || n < lo || n > hi {
			bad = errors.Join(bad, fmt.Errorf("server.properties: %s must be a number from %d to %d, not %q", k, lo, hi, props[k]))
		}
		return n
	}
	on := func(k string) bool {
		switch strings.ToLower(props[k]) {
		case "on", "true", "1", "yes":
			return true
		case "off", "false", "0", "no", "":
			return false
		}
		bad = errors.Join(bad, fmt.Errorf("server.properties: %s must be on or off, not %q", k, props[k]))
		return false
	}
	c.Motd, c.SubMotd, c.IP = props["motd"], props["sub-motd"], props["server-ip"]
	if c.Protocols, err = network.ParseProtocols(props["protocol"]); err != nil {
		bad = errors.Join(bad, fmt.Errorf("server.properties: protocol: %w", err))
	}
	c.Port, c.MaxPlayers = number("server-port", 0, 65535), number("max-players", 1, 100000)
	c.Whitelist, c.ForceGameMode, c.XboxAuth = on("white-list"), on("force-gamemode"), on("xbox-auth")
	c.PvP = on("pvp")
	c.Difficulty, c.ViewDistance = number("difficulty", 0, 3), number("view-distance", 2, 64)
	c.LevelName, c.LevelType, c.GeneratorSettings = props["level-name"], strings.ToLower(props["level-type"]), props["generator-settings"]
	if s := props["level-seed"]; s != "" {
		if c.LevelSeed, err = strconv.ParseInt(s, 10, 64); err != nil {
			for _, r := range s { // words make a seed as well
				c.LevelSeed = c.LevelSeed*31 + int64(r)
			}
		}
	} else {
		c.LevelSeed = time.Now().UnixNano()
	}
	var ok bool
	if c.GameMode, ok = ParseGameMode(props["gamemode"]); !ok {
		bad = errors.Join(bad, fmt.Errorf("server.properties: unknown gamemode %q", props["gamemode"]))
	}
	if b, c.notes, err = readSettings(path); err != nil {
		return c, errors.Join(bad, err)
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		bad = errors.Join(bad, fmt.Errorf("corelight.yml: %w", err))
	}
	strict := yaml.NewDecoder(bytes.NewReader(b))
	strict.KnownFields(true)
	if err := new(yaml.TypeError); errors.As(strict.Decode(new(Config)), &err) {
		for _, e := range err.Errors { // line 3: field worlsd not found in type server.Config
			if at, _, ok := strings.Cut(e, " not found in type"); ok {
				c.notes = append(c.notes, "corelight.yml: "+strings.Replace(at, "field ", "there is no setting ", 1))
			}
		}
	}
	if q := &c.Performance.Queues; q.Async > 1<<16 || q.ChunkWrites > 1<<16 || q.ChunkWrites > 0 && q.ChunkWrites < 16 {
		bad = errors.Join(bad, fmt.Errorf("corelight.yml: performance queues: async can be up to %d, and chunk-writes from 16 to %[1]d", 1<<16))
	}
	if w := &c.Performance.Workers; max(w.Chunks, w.Calculations, w.Files) > 256 {
		bad = errors.Join(bad, errors.New("corelight.yml: performance workers can be up to 256"))
	}
	if m := c.Performance.Memory.bytes; m > 0 && m < leastMemory {
		bad = errors.Join(bad, fmt.Errorf("corelight.yml: performance memory must be at least %dM", leastMemory>>20))
	}
	for _, t := range c.Transports {
		if t != "raknet" && t != "nethernet" {
			bad = errors.Join(bad, fmt.Errorf("corelight.yml: transports can be raknet and nethernet, not %q", t))
		}
	}
	if len(c.Transports) == 0 {
		bad = errors.Join(bad, errors.New("corelight.yml: transports needs at least one of raknet and nethernet"))
	}
	n := &c.NetherNet
	if n.Port < 0 || n.Port > 65535 {
		bad = errors.Join(bad, fmt.Errorf("corelight.yml: nethernet port must be from 0 to 65535, not %d", n.Port))
	} else if n.Port == 0 {
		n.Port = c.Port
	}
	if n.minPort, n.maxPort, err = udpPorts(n.UDPPorts, c.Port); err != nil {
		bad = errors.Join(bad, fmt.Errorf("corelight.yml: nethernet udp-ports: %w", err))
	}
	if (n.Certificate == "") != (n.Key == "") {
		bad = errors.Join(bad, errors.New("corelight.yml: nethernet needs both certificate and key, or neither"))
	}
	for _, a := range n.Addresses {
		if net.ParseIP(a) == nil {
			bad = errors.Join(bad, fmt.Errorf("corelight.yml: nethernet addresses must be IPs, not %q", a))
		}
	}
	c.MovesPerTick = max(10, c.MovesPerTick)
	c.ChunksPerTick, c.CompressionLevel = max(1, c.ChunksPerTick), max(1, min(9, c.CompressionLevel))
	c.Plugins.Call, c.Plugins.Start, c.Plugins.Restarts = max(10, min(60000, c.Plugins.Call)), max(1, min(600, c.Plugins.Start)), max(0, min(1000, c.Plugins.Restarts))
	c.Ticking.Radius, c.Ticking.Blocks = max(0, min(16, c.Ticking.Radius)), max(0, min(4096, c.Ticking.Blocks))
	return c, bad
}

// udpPorts reads "19133" or "20000-20999". Empty is the port after the server's.
func udpPorts(s string, server int) (lo, hi uint16, err error) {
	if s = strings.TrimSpace(s); s == "" {
		if server == 0 || server == 65535 {
			return 0, 0, nil // any
		}
		return uint16(server + 1), uint16(server + 1), nil
	}
	first, last, more := strings.Cut(s, "-")
	if !more {
		last = first
	}
	a, err1 := strconv.ParseUint(strings.TrimSpace(first), 10, 16)
	b, err2 := strconv.ParseUint(strings.TrimSpace(last), 10, 16)
	if err1 != nil || err2 != nil || a > b || a == 0 && b != 0 {
		return 0, 0, fmt.Errorf("%q isn't a port or a range such as 20000-20999", s)
	}
	return uint16(a), uint16(b), nil
}

// ---- ops, white list and bans

// Ban is a player who may not join.
type Ban struct {
	Name   string    `json:"name"`
	Reason string    `json:"reason,omitempty"`
	By     string    `json:"by,omitempty"`
	Date   time.Time `json:"date"`
	Until  time.Time `json:"until,omitzero"`
}

type lists struct {
	mu         sync.RWMutex
	path       string
	ops, white []string
	bans       []Ban
	ips        []Ban // the name is an address
}

func readNames(path string) ([]string, error) {
	b, err := fileOr(path, "")
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		// Accept legacy "name=true" entries.
		if l, _, _ = strings.Cut(strings.TrimSpace(l), "="); l != "" && l[0] != '#' {
			out = append(out, strings.ToLower(l))
		}
	}
	return out, err
}

func (l *lists) load(path string) (err error) {
	l.path = path
	if l.ops, err = readNames(filepath.Join(path, "ops.txt")); err != nil {
		return err
	}
	if l.white, err = readNames(filepath.Join(path, "white-list.txt")); err != nil {
		return err
	}
	b, err := fileOr(filepath.Join(path, "bans.json"), "[]")
	if err == nil {
		if err = json.Unmarshal(b, &l.bans); err != nil {
			err = fmt.Errorf("bans.json: %w", err)
		}
	}
	if err != nil {
		return err
	}
	if b, err = fileOr(filepath.Join(path, "banned-ips.json"), "[]"); err == nil {
		if err = json.Unmarshal(b, &l.ips); err != nil {
			err = fmt.Errorf("banned-ips.json: %w", err)
		}
	}
	return err
}

// change changes the lists and saves them.
func (l *lists) change(f func()) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	f()
	return l.save()
}

// names returns the names on the white list and the bans.
func (l *lists) names() (white, banned []string) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, b := range l.bans {
		banned = append(banned, b.Name)
	}
	return slices.Clone(l.white), banned
}

func (l *lists) pardon(name string) {
	l.bans = slices.DeleteFunc(slices.Clone(l.bans), func(b Ban) bool { return strings.EqualFold(b.Name, name) })
}

func (l *lists) save() error {
	b, err := json.MarshalIndent(l.bans, "", "  ")
	ips, err2 := json.MarshalIndent(l.ips, "", "  ")
	return errors.Join(err, err2, l.write("bans.json", b), l.write("banned-ips.json", ips),
		l.write("ops.txt", []byte(strings.Join(l.ops, "\n")+"\n")), l.write("white-list.txt", []byte(strings.Join(l.white, "\n")+"\n")))
}

// write replaces a file if it has to change.
func (l *lists) write(name string, b []byte) error {
	path := filepath.Join(l.path, name)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return writeSafely(path, b)
}

func (l *lists) isOp(n string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Contains(l.ops, strings.ToLower(n))
}

func (l *lists) whitelisted(n string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Contains(l.white, strings.ToLower(n))
}

func (l *lists) banned(n string) (Ban, bool) { return l.banOf(&l.bans, n) }

func (l *lists) bannedIP(ip string) (Ban, bool) { return l.banOf(&l.ips, ip) }

func (l *lists) banOf(list *[]Ban, n string) (Ban, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, b := range *list {
		if strings.EqualFold(b.Name, n) && (b.Until.IsZero() || time.Now().Before(b.Until)) {
			return b, true
		}
	}
	return Ban{}, false
}

func toggleName(list []string, name string, on bool) []string {
	name = strings.ToLower(name)
	list = slices.DeleteFunc(slices.Clone(list), func(n string) bool { return n == name })
	if on {
		list = append(list, name)
	}
	return list
}

// writeFile replaces a file so that a crash can't leave half of it.
func writeFile(path string, b []byte) error { return replaceFile(path, b, false) }

// writeSafely is for files that must not be empty after a power failure either. It takes longer.
func writeSafely(path string, b []byte) error { return replaceFile(path, b, true) }

func replaceFile(path string, b []byte, sync bool) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil && sync {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// ---- small helpers

var formatCode = regexp.MustCompile(`§.`)

// Clean removes colour codes and control characters from a text.
func Clean(s string) string {
	s = strings.ToValidUTF8(formatCode.ReplaceAllString(s, ""), "")
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' || r == 0x7f || r == '§' {
			return -1
		}
		return r
	}, s)
}

func networkTag(c *nbt.Compound) *types.CacheableNbt {
	if c == nil {
		c = &nbt.Compound{}
	}
	return types.NewCacheableNbt(c)
}

func packetBatch(p *Player, pk packet.Packet) ([]byte, error) {
	return network.Batch(p.Protocol(), network.Compression{Level: 1, Threshold: 1 << 30}, pk) // packs are compressed already
}
