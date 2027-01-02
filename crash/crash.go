// Package crash finds out why the server ended if nobody stopped it, and tells it.
//
// A program can't say anything when the system ends it, for example because there is no memory left. So while the server runs,
// it keeps notes in a file, and a second, tiny copy of the program waits next to it. When the server is gone without having put its
// notes away, that one writes to the log what has happened. If it was ended too, the next start does it.
package crash

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync"
	"syscall"
	"time"

	"corelight/cpus"
	"corelight/internal/computer"
)

const (
	// Variable tells the program to be the one that waits. Its value is the folder of the server.
	Variable       = "CORELIGHT_WATCH"
	parentVariable = "CORELIGHT_WATCH_PID"
	// Every is how often Note should be called.
	Every = 5 * time.Second
	// Folder is where the reports are, in the folder of the server.
	Folder = "crashes"

	notesFile  = "running.json" // in the folder cache
	outputFile = "crash.txt"    // what Go writes when the program crashes
	notesSize  = 4096
	mostOutput = 4 << 20
)

// Notes is how the server was doing a short time ago.
type Notes struct {
	PID     int       `json:"pid"`
	Version string    `json:"version"`
	Started time.Time `json:"started"`
	Boot    string    `json:"boot,omitempty"`
	// Here and All are how many programs the system has ended for lack of memory.
	Here int64 `json:"kills_here,omitempty"`
	All  int64 `json:"kills,omitempty"`

	At       time.Time `json:"at"`
	Doing    string    `json:"doing"` // "starting", "running" or "stopping"
	Players  int       `json:"players"`
	Worlds   int       `json:"worlds"`
	Plugins  string    `json:"plugins,omitempty"`
	TPS      float64   `json:"tps"`
	Used     int64     `json:"memory"`       // what the server can't do without, in bytes
	Limit    int64     `json:"memory_limit"` // 0 if there's none
	Held     int64     `json:"memory_held"`  // with garbage
	Left     int64     `json:"memory_left"`  // for all programs, in the computer or container
	Total    int64     `json:"memory_total"`
	Together bool      `json:"container,omitempty"`
}

// Watch is a server that is being watched.
type Watch struct {
	mu     sync.Mutex
	dir    string
	file   *os.File
	output *os.File
	notes  Notes
	pipe   io.Closer // held open until the end
	ended  bool
}

// Start begins to watch this program, which runs the server of a folder. An error is no reason not to start the server.
func Start(dir, version string) (*Watch, error) {
	cache := filepath.Join(dir, "cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(cache, notesFile), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	for try := 0; ; try++ { // whoever looks at the end of the last server may still have it
		if err = computer.Hold(f); err == nil {
			break
		}
		if try == 20 || !errors.Is(err, computer.ErrHeld) {
			f.Close()
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	w := &Watch{dir: dir, file: f, notes: Notes{PID: os.Getpid(), Version: version, Started: time.Now(), Boot: computer.Boot(), Doing: "starting"}}
	w.Note(nil)
	w.output, err = os.Create(filepath.Join(cache, outputFile))
	if err == nil {
		err = debug.SetCrashOutput(w.output, debug.CrashOptions{})
	}
	return w, errors.Join(err, w.follow())
}

// follow starts the program that waits.
func (w *Watch) follow() error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(w.dir)
	if err != nil {
		return err
	}
	cmd := exec.Command(program)
	cmd.Env = append(os.Environ(), Variable+"="+dir, parentVariable+"="+strconv.Itoa(os.Getpid()), "GOMAXPROCS=1", "GOMEMLIMIT=off")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		pipe.Close()
		return err
	}
	w.pipe = pipe
	go cmd.Wait()
	return nil
}

// Wait is all that the program does that waits: it returns when the server is gone, with the reason if it wasn't stopped.
func Wait(dir string) *Death {
	// Who ends the server this way means the server, and this one is still needed until then.
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// Keep a handle to the actual server. After its death Getppid can return
	// an unrelated process if the pipe and timer become ready together.
	pid, _ := strconv.Atoi(os.Getenv(parentVariable))
	var server *os.Process
	if pid > 0 && pid == os.Getppid() {
		server, _ = os.FindProcess(pid)
		if server != nil {
			defer server.Release()
		}
	}
	gone := make(chan struct{})
	go func() {
		io.Copy(io.Discard, os.Stdin)
		close(gone)
	}()
	out := filepath.Join(dir, "cache", outputFile)
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for size := int64(0); ; {
		select {
		case <-gone:
			return Last(dir)
		case <-t.C:
		}
		// Windows may cache the directory entry's size until the writer
		// closes its handle. Inspect the open file even when the writer hangs.
		f, err := os.Open(out)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		f.Close()
		if err != nil || st.Size() == 0 {
			continue
		}
		if st.Size() > size { // it's still writing
			size = st.Size()
			continue
		}
		// It has crashed but doesn't end. Without any memory, Windows can't even do that sometimes.
		if server != nil && os.Getppid() == pid {
			if err := server.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				fmt.Fprintf(os.Stderr, "CoreLight crashed but could not be terminated: %v\n", err)
			}
		}
	}
}

// lookEvery is how often the one who waits looks whether the server has crashed without ending.
const lookEvery = 2 * time.Second

// Note remembers how the server is doing. change sets what has changed since the last time.
func (w *Watch) Note(change func(*Notes)) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return
	}
	n := &w.notes
	if change != nil {
		change(n)
	}
	n.At = time.Now()
	n.Here, n.All = cpus.Kills()
	left, all := cpus.Free()
	n.Left, n.Total, n.Together = left, all.Bytes, all.Container
	b, err := json.Marshal(n)
	if err != nil || len(b) > notesSize {
		return
	}
	// It always has the same length, so there's never half of it, and nothing has to be renamed.
	line := make([]byte, notesSize)
	for i := copy(line, b); i < len(line); i++ {
		line[i] = ' '
	}
	w.file.WriteAt(line, 0)
}

// End must be called when the server has been stopped as it should. What ends the program later isn't told any more.
func (w *Watch) End() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return
	}
	w.ended = true
	w.file.Truncate(0) // for the one who waits, if the file can't be deleted
	w.file.Close()
	os.Remove(filepath.Join(w.dir, "cache", notesFile))
	if w.output != nil {
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		w.output.Close()
		os.Remove(filepath.Join(w.dir, "cache", outputFile))
	}
	if w.pipe != nil {
		w.pipe.Close()
	}
}

// Last finds out how the server of a folder ended the last time. It's nil if it was stopped, or runs, or somebody knows already.
func Last(dir string) *Death {
	path := filepath.Join(dir, "cache", notesFile)
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	for try := 0; ; try++ { // the system may need a moment to let go of what the server held
		if err = computer.Hold(f); err == nil {
			break
		}
		if try == 20 {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	b, err := io.ReadAll(io.LimitReader(f, notesSize))
	if err != nil || len(b) == 0 {
		return nil
	}
	d := &Death{Found: time.Now()}
	known := json.Unmarshal(b, &d.Notes) == nil && !d.Notes.Started.IsZero()
	out := filepath.Join(dir, "cache", outputFile)
	d.Output = read(out, mostOutput)
	f.Truncate(0) // now nobody else tells it
	defer os.Remove(path)
	defer os.Remove(out)
	if !known {
		return nil
	}
	now := situation{boot: computer.Boot()}
	now.here, now.all = cpus.Kills()
	d.explain(now)
	d.write(dir)
	return d
}

func read(path string, most int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, most))
	return string(b)
}

// Log writes to the log what has happened. late tells that it's found out at the next start.
func (d *Death) Log(log *slog.Logger, late bool) {
	begin := "CoreLight has ended without being stopped: "
	if late {
		begin = fmt.Sprintf("The last time CoreLight ended without being stopped (%s): ", d.Notes.At.Format(time.DateTime))
	}
	log.Error(begin + d.Reason)
	for _, l := range d.Details {
		log.Error("  " + l)
	}
	if d.Advice != "" {
		log.Error("What to do: " + d.Advice)
	}
	if d.File != "" {
		log.Error("Everything that is known about it is in " + d.File)
	}
}
