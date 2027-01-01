package crash

import (
	"fmt"
	"math"
	"runtime"
	"runtime/metrics"
	"slices"
	"strings"
	"time"
)

// user is a part of the program that has memory.
type user struct {
	name  string
	bytes int64
}

// Memory writes a report about what has the memory of the program, and says which part has the most. The numbers are estimates.
func Memory(dir, state string) (file, most string, err error) {
	users, all := memoryUsers()
	var b strings.Builder
	fmt.Fprintf(&b, "CoreLight needs nearly all of the memory that it may use.\n\n%s\n\n---- what has the memory (estimated, %d MB altogether)\n\n", state, all>>20)
	for _, u := range users[:min(40, len(users))] {
		fmt.Fprintf(&b, "%8.1f MB  %s\n", float64(u.bytes)/(1<<20), u.name)
	}
	if len(users) > 0 {
		most = fmt.Sprintf("%s (%d MB)", users[0].name, users[0].bytes>>20)
	}
	file, err = Report(dir, "memory", time.Now(), b.String())
	return file, most, err
}

// memoryUsers adds up what is in use by who asked for it: a plugin, or a function of CoreLight or a library.
func memoryUsers() (users []user, all int64) {
	n, _ := runtime.MemProfile(nil, false)
	var records []runtime.MemProfileRecord
	for {
		records = make([]runtime.MemProfileRecord, n+50)
		var ok bool
		if n, ok = runtime.MemProfile(records, false); ok {
			records = records[:n]
			break
		}
	}
	sums := map[string]int64{}
	rate := float64(runtime.MemProfileRate)
	for _, r := range records {
		count, bytes := float64(r.InUseObjects()), float64(r.InUseBytes())
		if count <= 0 || bytes <= 0 {
			continue
		}
		if rate > 1 { // only some are looked at, and the small ones more rarely
			bytes /= 1 - math.Exp(-bytes/count/rate)
		}
		sums[owner(r.Stack())] += int64(bytes)
		all += int64(bytes)
	}
	for name, n := range sums {
		users = append(users, user{name, n})
	}
	slices.SortFunc(users, func(a, b user) int {
		if a.bytes != b.bytes {
			return int(min(1, max(-1, b.bytes-a.bytes)))
		}
		return strings.Compare(a.name, b.name)
	})
	return users, all
}

func owner(pcs []uintptr) string {
	own, first := "", ""
	frames := runtime.CallersFrames(pcs)
	for {
		f, more := frames.Next()
		if m := pluginCode.FindStringSubmatch(f.Function); m != nil {
			return "plugin " + m[1] + " in " + f.Function
		}
		if own == "" && strings.HasPrefix(f.Function, "corelight/") {
			own = f.Function
		}
		if first == "" && !strings.HasPrefix(f.Function, "runtime.") {
			first = f.Function
		}
		if !more {
			break
		}
	}
	if own == "" {
		own = first
	}
	return own
}

// Held is how much memory the program has from the system, with garbage.
func Held() int64 {
	m := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(m)
	return int64(m[0].Value.Uint64() - m[1].Value.Uint64())
}
