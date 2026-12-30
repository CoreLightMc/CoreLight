package server

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// These tests need an empty MySQL server: MYSQL_TEST=root:password@127.0.0.1:3306 go test ./server -run MySQL
func testMySQL(t *testing.T) MySQLConfig {
	v := os.Getenv("MYSQL_TEST")
	if v == "" {
		t.Skip("MYSQL_TEST isn't set")
	}
	var c MySQLConfig
	login, addr, _ := strings.Cut(v, "@")
	c.User, c.Password, _ = strings.Cut(login, ":")
	host, port, _ := strings.Cut(addr, ":")
	c.Host = host
	fmt.Sscan(port, &c.Port)
	return c
}

type lockedBuffer struct {
	sync.Mutex
	bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.String()
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Error(err)
	}
}

func TestMySQL(t *testing.T) {
	conf := testMySQL(t)
	var ctx *Context
	s := start(t, t.TempDir(), Plugin{Name: "A", Enable: func(c *Context) error { ctx = c; return nil }})
	defer stop(t, s)
	var log lockedBuffer
	s.Log = slog.New(slog.NewTextHandler(&log, nil))

	if _, err := ctx.MySQL(); err == nil || !strings.Contains(err.Error(), "corelight.yml") {
		t.Fatal("no settings:", err)
	}
	s.Conf.MySQL = conf
	db, err := ctx.MySQL()
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"DROP DATABASE IF EXISTS corelight_test", "CREATE DATABASE corelight_test", "DROP USER IF EXISTS corelight_test",
		"CREATE USER corelight_test IDENTIFIED WITH caching_sha2_password BY 'p@ss:/?#word'", "GRANT ALL ON corelight_test.* TO corelight_test"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	defer db.Exec("DROP DATABASE corelight_test")

	// Signing in with a password, the way new MySQL servers do it.
	other := conf
	other.User, other.Password, other.Database = "corelight_test", "p@ss:/?#word", "corelight_test"
	db, err = ctx.MySQL(other)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := ctx.MySQL(other); again != db || err != nil {
		t.Error("the connections aren't shared", err)
	}
	wrong := other
	wrong.Password = "guess"
	if _, err := ctx.MySQL(wrong); err == nil || strings.Contains(err.Error(), "guess") {
		t.Error("wrong password:", err)
	}

	_, err = db.Exec(`CREATE TABLE player (name VARCHAR(32) PRIMARY KEY, money BIGINT NOT NULL, last_seen DATETIME(3) NULL, note TEXT NULL, vip BOOL NOT NULL DEFAULT 0, ratio DOUBLE NULL) CHARACTER SET utf8mb4`)
	check(t, err)
	now := time.Now().Truncate(time.Millisecond)
	note := `سلام 🎮 '; DROP TABLE player; -- \' " ` + "\x00\n"
	_, err = db.Exec("INSERT INTO player (name, money, last_seen, note, vip, ratio) VALUES (?, ?, ?, ?, ?, ?), (?, ?, NULL, NULL, 0, NULL)", "steve", 100, now, note, true, 1.5, "alex", 1<<60)
	check(t, err)
	type row struct {
		Name     string
		Money    int64
		LastSeen time.Time
		Text     string `db:"note"`
		VIP      bool
		Ratio    *float64
		unused   int
	}
	list, err := Rows[row](db, "SELECT * FROM player ORDER BY money")
	check(t, err)
	if len(list) != 2 || list[0].Name != "steve" || !list[0].LastSeen.Equal(now) || list[0].Text != note || !list[0].VIP || *list[0].Ratio != 1.5 ||
		list[1].Money != 1<<60 || !list[1].LastSeen.IsZero() || list[1].Ratio != nil {
		t.Errorf("%+v", list)
	}
	if n, found, err := Row[int](db, "SELECT COUNT(*) FROM player WHERE note = ?", note); n != 1 || !found || err != nil {
		t.Error(n, found, err)
	}
	if _, found, err := Row[string](db, "SELECT name FROM player WHERE name = ?", "nobody"); found || err != nil {
		t.Error(found, err)
	}
	if _, err := Rows[struct{ Name string }](db, "SELECT * FROM player"); err == nil {
		t.Error("columns without a field were ignored")
	}

	// Transactions that lock the same rows in different orders: some are ended by the database and must run again.
	_, err = db.Exec("UPDATE player SET money = 1000")
	check(t, err)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			from, to := "steve", "alex"
			if i%2 == 0 {
				from, to = to, from
			}
			check(t, db.Transaction(func(tx *sql.Tx) error {
				if _, err := tx.Exec("UPDATE player SET money = money - 5 WHERE name = ?", from); err != nil {
					return err
				}
				_, err := tx.Exec("UPDATE player SET money = money + 5 WHERE name = ?", to)
				return err
			}))
		}()
	}
	wg.Wait()
	no := errors.New("no")
	if err := db.Transaction(func(tx *sql.Tx) error { tx.Exec("DELETE FROM player"); return no }); err != no {
		t.Error(err)
	}
	if m, err := Rows[int64](db, "SELECT money FROM player"); err != nil || len(m) != 2 || m[0] != 1000 || m[1] != 1000 {
		t.Error(m, err)
	}

	// The database ends all connections, as after a restart.
	admin, err := ctx.MySQL()
	check(t, err)
	ids, err := Rows[int64](admin, "SELECT id FROM information_schema.processlist WHERE user = 'corelight_test'")
	check(t, err)
	if len(ids) == 0 {
		t.Error("no connections")
	}
	for _, id := range ids {
		admin.Exec(fmt.Sprint("KILL ", id))
	}
	time.Sleep(100 * time.Millisecond)
	failed := 0
	for range 20 {
		if _, _, err := Row[int](db, "SELECT 1"); err != nil {
			failed++
			t.Log("after the break:", err)
		}
	}
	t.Log(len(ids), "connections ended,", failed, "of 20 queries failed")
	if failed > 1 {
		t.Error("more than the first query failed")
	}

	// A query in a loop of the game works, but is complained about once.
	for range 3 {
		s.defaultWorld.Wait(func() {
			_, _, err := Row[int](db, "SELECT 1")
			check(t, err)
		})
	}
	if n := strings.Count(log.String(), "lets the game wait"); n != 1 || !strings.Contains(log.String(), "database_test.go") {
		t.Errorf("%d warnings: %s", n, log.String())
	}
}

// What a plugin saves when players leave and when it ends must be there after the server has stopped.
func TestAsyncWorkIsFinished(t *testing.T) {
	var saved atomic.Int32
	var where atomic.Value
	s := start(t, t.TempDir(), Plugin{Name: "A", Enable: func(c *Context) error {
		On(c, Normal, func(e *PlayerQuitEvent) {
			Async(c, func() int { time.Sleep(200 * time.Millisecond); saved.Add(1); return 0 }, nil)
		})
		c.Later(1, func() {
			AsyncFor(c, c.Server.defaultWorld, func() (int, error) { return 7, errors.New("x") }, func(v int, err error) {
				c.Server.defaultWorld.mine()
				where.Store(fmt.Sprint(v, err))
			})
		})
		return nil
	}, Disable: func(c *Context) {
		Async(c, func() int { time.Sleep(100 * time.Millisecond); saved.Add(1); return 0 }, nil)
	}})
	p := wanderer(t, s, "Steve")
	s.defaultWorld.Wait(func() { p.joined.Store(true) })
	time.Sleep(200 * time.Millisecond)
	stop(t, s)
	if saved.Load() != 2 || where.Load() != "7 x" {
		t.Error(saved.Load(), "saved;", where.Load())
	}
}
