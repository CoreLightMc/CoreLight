package world

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"corelight/block"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

const (
	storageVersion = 10
	// networkVersion is what NetherGames' server writes; it doesn't open worlds with a higher one.
	networkVersion = 2168
)

// Level is the content of level.dat: the world's name, time, spawn and other settings. Its methods can be used from anywhere, as worlds
// are saved while others ask for the spawn or the seed.
type Level struct {
	Tag *nbt.Compound

	mu sync.RWMutex
}

// NewLevel makes the settings of a new world. The generator is "flat", "void" or one a plugin adds.
func NewLevel(name, generator, options string, seed int64, spawn BlockPos) *Level {
	kind := int64(1)
	if generator == "flat" {
		kind = 2
	}
	return &Level{Tag: nbt.NewCompound().
		SetInt("DayCycleStopTime", -1).
		SetInt("Difficulty", 2).
		SetByte("ForceGameType", 0).
		SetInt("GameType", 0).
		SetInt("Generator", kind).
		SetLong("LastPlayed", time.Now().Unix()).
		SetString("LevelName", name).
		SetInt("NetworkVersion", networkVersion).
		SetLong("RandomSeed", seed).
		SetInt("SpawnX", int64(spawn.X)).
		SetInt("SpawnY", int64(spawn.Y)).
		SetInt("SpawnZ", int64(spawn.Z)).
		SetInt("StorageVersion", storageVersion).
		SetLong("Time", 0).
		SetByte("commandsEnabled", 1).
		SetByte("hasBeenLoadedInCreative", 1).
		SetString("generatorName", generator).
		SetString("generatorOptions", options)}
}

func readLevel(path string) (*Level, error) {
	b, err := os.ReadFile(filepath.Join(path, "level.dat"))
	if err != nil {
		return nil, err
	}
	if len(b) <= 8 {
		return nil, errors.New("level.dat is cut off")
	}
	t, _, err := nbt.ReadCompound(b[8:], nbt.LittleEndian)
	if err != nil {
		return nil, fmt.Errorf("level.dat: %w", err)
	}
	if v := t.GetInt("StorageVersion", -1); v < 0 || v > storageVersion {
		return nil, fmt.Errorf("level.dat has storage version %d, which isn't supported", v)
	}
	if v := t.GetInt("NetworkVersion", -1); v > block.LatestProtocol {
		return nil, fmt.Errorf("the world is from a newer version of the game (%d)", v)
	}
	l := &Level{Tag: t}
	if _, ok := t.Get("generatorName").(nbt.String); !ok {
		name, options := "default", ""
		if t.GetInt("Generator", 1) == 2 {
			name, options = "flat", "2;7,3,3,2;1"
		}
		t.SetString("generatorName", name).SetString("generatorOptions", options)
	}
	return l, nil
}

func (l *Level) save(path string) error { return writeLevel(path, l.Encode()) }

// Encode returns the content of level.dat.
func (l *Level) Encode() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Tag.SetInt("StorageVersion", storageVersion)
	l.Tag.SetInt("NetworkVersion", max(networkVersion, l.Tag.GetInt("NetworkVersion")))
	raw := nbt.Write(l.Tag, nbt.LittleEndian)
	b := binary.LittleEndian.AppendUint32(nil, storageVersion)
	return append(binary.LittleEndian.AppendUint32(b, uint32(len(raw))), raw...)
}

func writeLevel(path string, b []byte) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	// Write next to it and rename, so that a crash can't leave half a file.
	tmp := filepath.Join(path, "level.dat.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync() // after a power failure the new file could be empty otherwise, and the world wouldn't open
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(path, "level.dat"))
}

// Name is the world's name as saved, which may differ from its folder.
func (l *Level) Name() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.Tag.GetString("LevelName")
}

// Generator is the name of what makes new chunks, and its options.
func (l *Level) Generator() (name, options string) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.Tag.GetString("generatorName"), l.Tag.GetString("generatorOptions")
}

// Seed is the number the world was made from.
func (l *Level) Seed() int64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.Tag.GetLong("RandomSeed")
}

// Time is the time of day in ticks, counting on over the days.
func (l *Level) Time() int64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if v, ok := l.Tag.Get("Time").(nbt.Int); ok { // some older worlds
		return int64(v)
	}
	return l.Tag.GetLong("Time")
}

// SetTime changes the time.
func (l *Level) SetTime(t int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Tag.SetLong("Time", t)
}

// Spawn is where players start.
func (l *Level) Spawn() BlockPos {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return BlockPos{int32(l.Tag.GetInt("SpawnX")), int32(l.Tag.GetInt("SpawnY")), int32(l.Tag.GetInt("SpawnZ"))}
}

// SetSpawn changes where players start.
func (l *Level) SetSpawn(p BlockPos) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Tag.SetInt("SpawnX", int64(p.X)).SetInt("SpawnY", int64(p.Y)).SetInt("SpawnZ", int64(p.Z))
}

// Difficulty is 0 (peaceful) to 3 (hard).
func (l *Level) Difficulty() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return int(l.Tag.GetInt("Difficulty", 2))
}

// SetDifficulty changes the difficulty.
func (l *Level) SetDifficulty(d int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Tag.SetInt("Difficulty", int64(d))
}
