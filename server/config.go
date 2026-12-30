package server

import (
	"bufio"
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

// Config holds the settings. The first part is in server.properties with PocketMine's names, the second in server.yml.
type Config struct {
	Motd              string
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

	Performance struct {
		CPU     autoNumber `yaml:"cpu"`
		Workers autoNumber `yaml:"workers"`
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
}

const defaultProperties = `# Settings of the server. They have the same names as in PocketMine.
motd=CoreLight
server-ip=0.0.0.0
server-port=19132
max-players=100
white-list=off
gamemode=survival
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
performance:
  # How many logical CPUs the server may use at the same time. auto takes all that the system or the container allows.
  # The server works with one as well; more CPUs help when several worlds are busy or many new chunks are needed.
  cpu: auto
  # How many chunks are made and encoded at the same time. auto is three quarters of the CPUs, at least 2.
  workers: auto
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
	return b, err
}

func loadConfig(path string) (Config, error) {
	c := Config{Encryption: true, CompressionLevel: 1, CompressionThreshold: 256, ChunksPerTick: 4, MovesPerTick: 150, AutosaveMinutes: 5, SavePlayerData: true, Transports: []string{"raknet"}}
	c.Ticking.Radius, c.Ticking.Blocks = 3, 3
	b, err := fileOr(filepath.Join(path, "server.properties"), defaultProperties)
	if err != nil {
		return c, err
	}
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
	c.Motd, c.IP = props["motd"], props["server-ip"]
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
	if b, err = fileOr(filepath.Join(path, "server.yml"), defaultYAML); err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		bad = errors.Join(bad, fmt.Errorf("server.yml: %w", err))
	}
	for _, t := range c.Transports {
		if t != "raknet" && t != "nethernet" {
			bad = errors.Join(bad, fmt.Errorf("server.yml: transports can be raknet and nethernet, not %q", t))
		}
	}
	if len(c.Transports) == 0 {
		bad = errors.Join(bad, errors.New("server.yml: transports needs at least one of raknet and nethernet"))
	}
	n := &c.NetherNet
	if n.Port < 0 || n.Port > 65535 {
		bad = errors.Join(bad, fmt.Errorf("server.yml: nethernet port must be from 0 to 65535, not %d", n.Port))
	} else if n.Port == 0 {
		n.Port = c.Port
	}
	if n.minPort, n.maxPort, err = udpPorts(n.UDPPorts, c.Port); err != nil {
		bad = errors.Join(bad, fmt.Errorf("server.yml: nethernet udp-ports: %w", err))
	}
	if (n.Certificate == "") != (n.Key == "") {
		bad = errors.Join(bad, errors.New("server.yml: nethernet needs both certificate and key, or neither"))
	}
	for _, a := range n.Addresses {
		if net.ParseIP(a) == nil {
			bad = errors.Join(bad, fmt.Errorf("server.yml: nethernet addresses must be IPs, not %q", a))
		}
	}
	c.MovesPerTick = max(10, c.MovesPerTick)
	c.ChunksPerTick, c.CompressionLevel = max(1, c.ChunksPerTick), max(1, min(9, c.CompressionLevel))
	c.Ticking.Radius, c.Ticking.Blocks = max(0, min(16, c.Ticking.Radius)), max(0, min(4096, c.Ticking.Blocks))
	return c, bad
}

// autoNumber is a number in server.yml that can also be "auto", which is 0.
type autoNumber int

func (n *autoNumber) UnmarshalYAML(v *yaml.Node) error {
	if strings.EqualFold(v.Value, "auto") || v.Value == "" {
		*n = 0
		return nil
	}
	i, err := strconv.Atoi(v.Value)
	if err != nil || i < 1 {
		return fmt.Errorf("line %d: must be auto or a number from 1, not %q", v.Line, v.Value)
	}
	*n = autoNumber(i)
	return nil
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
		// PocketMine writes "name=true".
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
	return errors.Join(err, err2, writeFile(filepath.Join(l.path, "bans.json"), b), writeFile(filepath.Join(l.path, "banned-ips.json"), ips),
		writeFile(filepath.Join(l.path, "ops.txt"), []byte(strings.Join(l.ops, "\n")+"\n")),
		writeFile(filepath.Join(l.path, "white-list.txt"), []byte(strings.Join(l.white, "\n")+"\n")))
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
func writeFile(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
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
