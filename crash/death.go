package crash

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"corelight/internal/computer"
)

// Death is the end of a server that nobody stopped.
type Death struct {
	Notes  Notes  // from shortly before
	Output string // what Go has written, if the program crashed by itself
	Found  time.Time

	Reason  string
	Details []string
	Advice  string
	File    string // with the whole report
}

// situation is what can be found out afterwards.
type situation struct {
	boot      string
	here, all int64
}

const noMemory = "there was NO MEMORY LEFT"

const (
	kept     = 20 // reports
	logLines = 60 // of the log in a report
)

func (d *Death) explain(now situation) {
	n := d.Notes
	moreMemory := "give the server more memory or take away what needs it: a smaller view-distance in server.properties, fewer plugins, fewer other programs. " +
		"A limit for CoreLight itself is performance: memory in corelight.yml; it should be clearly below what the computer or container has."
	full := n.Total > 0 && n.Left < max(n.Total/50, 64<<20) || n.Together && n.Left < n.Total/20
	switch {
	case d.Output != "":
		d.crashed(moreMemory)
	case !computer.SameBoot(n.Boot, now.boot):
		d.Reason = "the computer was restarted or lost its power while the server was running"
	case now.here > n.Here:
		d.Reason = "the system ended it because there was NO MEMORY LEFT (the limit of its container was used up)"
		d.Advice = moreMemory
	case now.all > n.All:
		d.Reason = "the system ended it because the computer had NO MEMORY LEFT"
		d.Advice = moreMemory
	case full:
		d.Reason = "most probably there was NO MEMORY LEFT, so the system or the panel ended it"
		d.Advice = moreMemory
	default:
		d.Reason = "something ended it from outside, without giving it a chance to save: the kill button of a panel, the task manager, a closed window or the system. " +
			"It could also be a plugin that ends the program itself (os.Exit or log.Fatal)"
		d.Advice = "stop the server with the command stop, or with the stop button of the panel. If nobody ended it, look into the log of the panel or of the system."
	}
	d.Details = append(d.Details, d.state()...)
	if n.Doing == "running" {
		d.Details = append(d.Details, "What was done since the last saving may be lost (see autosave-minutes in corelight.yml)")
	}
}

func (d *Death) state() []string {
	n := d.Notes
	out := []string{fmt.Sprintf("It was %s, %v after the start. At most %v before the end, %d players were online at %.1f TPS", n.Doing, n.At.Sub(n.Started).Round(time.Second),
		Every, n.Players, n.TPS)}
	m := "Memory: nothing was measured yet"
	if n.Held > 0 {
		m = fmt.Sprintf("Memory: CoreLight needed %d MB and held %d MB", n.Used>>20, n.Held>>20)
	}
	if n.Limit > 0 {
		m += fmt.Sprintf(" (its limit was %d MB)", n.Limit>>20)
	}
	if n.Total > 0 {
		where := "the computer"
		if n.Together {
			where = "the container"
		}
		m += fmt.Sprintf("; %s had %d of %d MB left", where, n.Left>>20, n.Total>>20)
	}
	return append(out, m)
}

// crashed reads what Go has written.
func (d *Death) crashed(moreMemory string) {
	text := strings.ReplaceAll(d.Output, "\r\n", "\n")
	message := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "goroutine ") || line == "runtime stack:" {
			break
		}
		if m, ok := strings.CutPrefix(line, "panic: "); ok || message == "" { // the last one counts
			message = strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(m, "fatal error: ")), " [recovered]")
		}
	}
	// What Go itself gives up with is only written to the window and not here, but the functions tell what it was.
	own := text
	if i := strings.Index(text, "\ngoroutine "); i >= 0 {
		own = text[:i+1]
		if rest, _, more := strings.Cut(text[i+1:], "\n\n"); more || rest != "" {
			own += rest
		}
	} else if strings.HasPrefix(text, "goroutine ") {
		own, _, _ = strings.Cut(text, "\n\n")
	}
	in := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(own, p) })
	}
	report := "if it happens again, report it with the file below."
	switch {
	case in("runtime.newosproc", "failed to create new OS thread", "thread exhaustion", "-thread limit", "fatal error: newosproc"):
		d.Reason = "the system didn't let it start more threads"
		d.Advice = "check available memory and the process/thread limit (ulimit -u or pids.max); reduce performance.cpu if it is set manually."
	case message != "":
		d.Reason = "the program crashed: " + message
		d.Advice = report
		if strings.Contains(message, "out of memory") || strings.Contains(message, "cannot allocate memory") {
			d.Reason, d.Advice = noMemory, moreMemory
		}
	case in("runtime.sysUsedOS", "runtime.sysMapOS", "runtime.sysAllocOS", "runtime.sysReserveOS", "runtime.(*mheap).sysAlloc", "runtime.(*mheap).grow", "runtime.persistentalloc"):
		d.Reason, d.Advice = noMemory, moreMemory
	case in("maps.fatal(", "runtime.mapassign", "runtime.mapaccess"):
		d.Reason = "two parts of the program changed the same data at the same time (a map)"
		d.Advice = "data that a plugin uses in several worlds or goroutines needs a lock (sync.Mutex); " + report
	case in("runtime.newstack"):
		d.Reason = "a function called itself without an end (stack overflow)"
		d.Advice = report
	case in("runtime.checkdead"):
		d.Reason = "all parts of the program were waiting for each other (deadlock)"
		d.Advice = report
	case in("sync.fatal("):
		d.Reason = "a lock was used wrongly, such as an Unlock without a Lock (sync.Mutex)"
		d.Advice = report
	default:
		d.Reason = "the program crashed, and Go has given up; the window of the server may say more"
		d.Advice = report
	}
	function, at := place(text)
	if function != "" {
		d.Details = append(d.Details, "Where: "+function+" at "+at)
	}
	if p := Plugin(text); p != "" {
		d.Details = append(d.Details, "It happened in the code of the plugin "+p)
		d.Advice = "tell the author of the plugin " + p + " and show them the file below; until then, take the plugin out of the folder plugins."
		if d.Reason == noMemory {
			d.Advice = "the plugin " + p + " asked for memory last, so look at it first. Otherwise " + moreMemory
		}
	}
}

var pluginCode = regexp.MustCompile(`corelight/plugins/(?:local/)?([^/.\s(]+)`)

// Plugin is the name of the plugin whose code is in a stack, or "". The part that did it comes first in a stack, so the stacks of other
// goroutines don't count.
func Plugin(stack string) string {
	began := false
	for line := range strings.Lines(stack) {
		if strings.HasPrefix(line, "goroutine ") {
			began = true
		} else if began && strings.TrimSpace(line) == "" {
			break
		}
		if m := pluginCode.FindStringSubmatch(line); m != nil && !strings.HasPrefix(line, "created by ") {
			return m[1]
		}
	}
	return ""
}

// place is the function in a stack that was the last one before the crash, and its file and line.
func place(stack string) (function, at string) {
	lines := strings.Split(stack, "\n")
	from := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "goroutine ") })
	if from < 0 {
		return "", ""
	}
	for i := from + 1; i+1 < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
		f, file := lines[i], strings.TrimSpace(lines[i+1])
		if !strings.HasPrefix(lines[i+1], "\t") || strings.HasPrefix(f, "\t") {
			continue
		}
		if strings.HasPrefix(f, "runtime.") || strings.HasPrefix(f, "runtime/") || strings.HasPrefix(f, "panic(") || strings.HasPrefix(f, "internal/") || strings.HasPrefix(f, "created by ") {
			continue
		}
		if i := strings.LastIndexByte(f, '('); i > 0 {
			f = f[:i]
		}
		file, _, _ = strings.Cut(file, " +0x")
		return f, file
	}
	return "", ""
}

// write makes the report. The log already has no passwords in it, so neither has this.
func (d *Death) write(dir string) {
	var b strings.Builder
	n := d.Notes
	fmt.Fprintf(&b, "CoreLight v%s ended without being stopped.\n\n", n.Version)
	fmt.Fprintf(&b, "Reason: %s\n", d.Reason)
	for _, l := range d.Details {
		fmt.Fprintf(&b, "%s\n", l)
	}
	if d.Advice != "" {
		fmt.Fprintf(&b, "What to do: %s\n", d.Advice)
	}
	fmt.Fprintf(&b, "\nStarted:       %s\nLast seen:     %s\nFound out:     %s\nSystem:        %s/%s, %s, %d CPUs\nWorlds:        %d\nPlugins:       %s\n",
		n.Started.Format(time.DateTime), n.At.Format(time.DateTime), d.Found.Format(time.DateTime), runtime.GOOS, runtime.GOARCH, runtime.Version(), runtime.NumCPU(), n.Worlds, n.Plugins)
	if d.Output != "" {
		fmt.Fprintf(&b, "\n---- what the program wrote when it crashed\n\n%s\n", strings.TrimSpace(d.Output))
	}
	fmt.Fprintf(&b, "\n---- the end of server.log\n\n%s\n", tail(filepath.Join(dir, "server.log"), logLines))
	name, err := Report(dir, "crash", n.At, b.String())
	if err == nil {
		d.File = name
	}
}

// Report writes a file to the folder of the reports and returns its name from the folder of the server. Only the newest ones are kept.
func Report(dir, kind string, at time.Time, text string) (string, error) {
	folder := filepath.Join(dir, Folder)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	name := kind + "-" + at.Format("2006-01-02_15-04-05") + ".txt"
	if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
		return "", err
	}
	if old, _ := filepath.Glob(filepath.Join(folder, kind+"-????-??-??_??-??-??.txt")); len(old) > kept {
		slices.Sort(old)
		for _, f := range old[:len(old)-kept] {
			os.Remove(f)
		}
	}
	return Folder + "/" + name, nil
}

func tail(path string, lines int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const most = 64 << 10
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	b := make([]byte, min(most, st.Size()))
	if _, err := f.ReadAt(b, st.Size()-int64(len(b))); err != nil {
		return ""
	}
	all := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.Join(all[max(0, len(all)-lines):], "\n")
}
