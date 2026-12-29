package server

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

func TestMeter(t *testing.T) {
	begin := time.Now()
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.02*max(1, want) {
			t.Errorf("%s is %v, not %v", what, got, want)
		}
	}
	// Ticks of 10 ms and 5 ms of other work between.
	m := &meter{}
	m.start(begin.Add(tickTime))
	at := begin
	for range 150 {
		at = at.Add(tickTime)
		m.worked(5 * time.Millisecond)
		m.tick(at, at, 10*time.Millisecond, 0)
	}
	st := m.read(at.Add(20 * time.Millisecond))
	near("TPS", st.TPS, 20)
	near("load", st.Load, 0.3)
	near("load of ticks", st.TickLoad, 0.2)
	if st.Tick != 10*time.Millisecond || st.Late != 0 || st.Missed != 0 {
		t.Errorf("%+v", st)
	}
	// It hangs: nobody calls tick, but the numbers must show it.
	near("TPS after 2.5 s without a tick", m.read(at.Add(2500*time.Millisecond)).TPS, 10)
	near("TPS after a minute without a tick", m.read(at.Add(time.Minute)).TPS, 0)
	// Ticks that take 200 ms.
	for range 50 {
		due := at.Add(tickTime)
		at = at.Add(200 * time.Millisecond)
		m.tick(due, at, 200*time.Millisecond, 3)
	}
	st = m.read(at.Add(100 * time.Millisecond))
	near("slow TPS", st.TPS, 5)
	near("full load", st.Load, 1)
	if st.Missed != 150 || st.Late != 150*time.Millisecond || st.SlowestTick != 200*time.Millisecond {
		t.Errorf("%+v", st)
	}
	if st := (&meter{}).read(begin); st.TPS != 0 || st.Load != 0 {
		t.Errorf("before the start: %+v", st)
	}
}

// Work that needs a lot of time doesn't stop the ticks, slow ticks don't stop the work, and the order stays.
func TestTicksAndWork(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := worlds(t, s, 2)[1]
	var ticks int64
	w.Wait(func() { ticks = w.now })
	begin := time.Now()
	var order []int
	for i := range 1000 {
		w.Do(func() {
			order = append(order, i)
			for now := time.Now(); time.Since(now) < time.Millisecond; {
			}
		})
	}
	if q := w.Stats().Queue; q == 0 {
		t.Error("nothing waits")
	}
	w.Wait(func() { ticks = w.now - ticks })
	took := time.Since(begin)
	if want := int64(took / tickTime); ticks < want*7/10 {
		t.Errorf("%d ticks in %v of work, not %d", ticks, took, want)
	}
	if len(order) != 1000 || !slices.IsSorted(order) {
		t.Error("the work was done in the wrong order")
	}
	if st := w.Stats(); st.Wait < 500*time.Millisecond || st.Load < 0.15 || st.Load < st.TickLoad {
		t.Errorf("%+v", st)
	}

	slow := &sleeper{}
	w.Wait(func() {
		slow.body = w.newBody("sleeper", "", Location{World: w, Pos: Vec3{X: 1, Y: 5, Z: 1}}, 1, 1, 0, 0)
		w.spawn(slow)
	})
	time.Sleep(1300 * time.Millisecond)
	begin = time.Now()
	for range 200 {
		w.Do(func() { time.Sleep(time.Millisecond) })
	}
	w.Wait(func() {})
	if d := time.Since(begin); d > 5*time.Second {
		t.Errorf("work waits %v for slow ticks", d)
	}
	if st := w.Stats(); st.Missed == 0 || st.TPS > 19 || st.Late == 0 {
		t.Errorf("slow ticks: %+v", st)
	}
	w.Wait(slow.Remove)
}

// One player's work doesn't keep the loop from the others.
func TestMailIsShared(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	p := wanderer(t, s, "Busy")
	var order []int
	done := make(chan struct{})
	s.defaultWorld.Wait(func() {
		for i := range 300 {
			p.Do(func() { order = append(order, i); time.Sleep(time.Millisecond) })
		}
		p.Do(func() { close(done) })
	})
	begin := time.Now()
	s.defaultWorld.Wait(func() {})
	if d := time.Since(begin); d > 200*time.Millisecond {
		t.Errorf("others waited %v", d)
	}
	<-done
	if len(order) != 300 || !slices.IsSorted(order) {
		t.Error("wrong order")
	}
}

// sleeper makes each tick take 120 ms.
type sleeper struct{ body }

func (*sleeper) tick()               { time.Sleep(120 * time.Millisecond) }
func (*sleeper) save() *nbt.Compound { return nil }
