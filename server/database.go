package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"

	"corelight/redis"
)

func init() { mysql.SetLogger(&mysql.NopLogger{}) } // it also returns what it would write

// MySQLConfig says where a MySQL or MariaDB server is. It can be part of a plugin's own settings.
type MySQLConfig struct {
	Host           string `yaml:"host"` // a name, an IP or the path of a socket
	Port           int    `yaml:"port"`
	User           string `yaml:"user"`
	Password       string `yaml:"password"`
	Database       string `yaml:"database"`
	TLS            string `yaml:"tls"` // false, true, skip-verify or preferred
	MaxConnections int    `yaml:"max-connections"`
}

// or fills what is empty with the values of def.
func (c MySQLConfig) or(def MySQLConfig) MySQLConfig {
	if c.Host == "" && c.User == "" { // the same server
		c.Host, c.Port, c.User, c.Password, c.TLS = def.Host, def.Port, def.User, def.Password, def.TLS
	}
	if c.Database == "" {
		c.Database = def.Database
	}
	if c.MaxConnections <= 0 {
		c.MaxConnections = def.MaxConnections
	}
	return c
}

func (c MySQLConfig) dsn() string {
	m := mysql.NewConfig()
	m.Net = "tcp"
	if strings.HasPrefix(c.Host, "/") {
		m.Net, m.Addr = "unix", c.Host
	} else {
		if c.Host == "" {
			c.Host = "127.0.0.1"
		}
		if c.Port == 0 {
			c.Port = 3306
		}
		m.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	}
	m.User, m.Passwd, m.DBName, m.TLSConfig = c.User, c.Password, c.Database, c.TLS
	m.ParseTime, m.Loc, m.InterpolateParams = true, time.Local, true
	m.Timeout, m.ReadTimeout, m.WriteTimeout = 5*time.Second, 30*time.Second, 30*time.Second
	return m.FormatDSN()
}

// DB is a database. It's a sql.DB of Go's database/sql, with what plugins often need added to it.
//
// Its methods wait for the database, so use them within Async or AsyncFor. In Enable and Disable they can be used directly.
type DB struct {
	*sql.DB
	s *Server
}

type databases struct {
	mu    sync.Mutex
	sql   map[string]*DB
	redis map[redis.Options]*redis.Client
}

// MySQL connects to a database. Without a config it's the one of corelight.yml; whatever is empty in a config is taken from there,
// so that a plugin can only choose another database name. Plugins with the same settings share their connections.
//
// It returns an error if the database can't be reached now. Later the connection comes back by itself.
func (c *Context) MySQL(conf ...MySQLConfig) (*DB, error) {
	var m MySQLConfig
	if len(conf) > 0 {
		m = conf[0]
	}
	m = m.or(c.Server.Conf.MySQL)
	if m.User == "" {
		return nil, errors.New("no MySQL server is set: fill in mysql in corelight.yml")
	}
	if m.MaxConnections <= 0 {
		m.MaxConnections = 8
	}
	db, err := c.SQL("mysql", m.dsn())
	if err != nil {
		return nil, fmt.Errorf("MySQL: %w", err)
	}
	db.SetMaxOpenConns(m.MaxConnections)
	db.SetMaxIdleConns(m.MaxConnections)
	return db, nil
}

// SQL opens a database with any other driver for database/sql that the plugin imports. It's closed when the server stops.
func (c *Context) SQL(driverName, dsn string) (*DB, error) {
	d := &c.Server.databases
	key := driverName + "\n" + dsn
	d.mu.Lock()
	db := d.sql[key]
	d.mu.Unlock()
	if db == nil {
		raw, err := sql.Open(driverName, dsn)
		if err != nil {
			return nil, err
		}
		raw.SetConnMaxLifetime(5 * time.Minute) // before the server or something in between closes it
		raw.SetConnMaxIdleTime(2 * time.Minute)
		db = &DB{raw, c.Server}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := db.DB.PingContext(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sql[key] != nil {
		return d.sql[key], err
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	if d.sql == nil {
		d.sql = map[string]*DB{}
	}
	d.sql[key] = db
	return db, nil
}

// Redis connects to a Redis server. Without options it's the one of corelight.yml. Plugins with the same settings share their
// connections. Its methods wait for the answer, so use them within Async or AsyncFor.
func (c *Context) Redis(options ...redis.Options) (*redis.Client, error) {
	o := c.Server.Conf.Redis
	if len(options) > 0 && options[0].Host != "" {
		o = options[0]
	}
	if o.Host == "" {
		return nil, errors.New("no Redis server is set: fill in redis in corelight.yml")
	}
	d := &c.Server.databases
	d.mu.Lock()
	r := d.redis[o]
	if r == nil {
		r = redis.New(o)
		r.OnUse = func() { c.Server.waitsFor("Redis") }
		if d.redis == nil {
			d.redis = map[redis.Options]*redis.Client{}
		}
		d.redis[o] = r
	}
	d.mu.Unlock()
	return r, r.Ping()
}

// Subscribe calls f in the server's loop for every message on the channels of Redis, until the plugin ends or stop is called.
// A channel with a * is a pattern, such as "chat:*".
func (c *Context) Subscribe(r *redis.Client, f func(channel, message string), channels ...string) (stop func()) {
	stop = r.Subscribe(func(channel, message string) {
		c.Server.Do(func() {
			if c.enabled.Load() {
				c.protectIn(&c.Server.loop, "Redis message", func() { f(channel, message) })
			}
		})
	}, func(err error) { c.Log.Warn("the connection for Redis messages broke, trying again", "err", err) }, channels...)
	c.atEnd(stop)
	return stop
}

func (d *databases) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, db := range d.sql {
		db.Close()
	}
	for _, r := range d.redis {
		r.Close()
	}
}

// waitsFor complains if something slow is done in a loop of the game.
func (s *Server) waitsFor(what string) {
	if _, ok := loops.Load(goroutine()); !ok || s.stopping.Load() {
		return
	}
	var pcs [32]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	for {
		f, more := frames.Next()
		own := strings.HasPrefix(f.Function, "corelight/server.") && !strings.HasSuffix(f.File, "_test.go")
		if !own && !strings.HasPrefix(f.Function, "corelight/redis.") && !strings.HasPrefix(f.Function, "database/sql.") {
			at := fmt.Sprintf("%s:%d", f.File, f.Line)
			if _, told := s.complained.LoadOrStore(at, true); !told {
				s.Log.Warn("a plugin lets the game wait for "+what+", which makes players lag; it must do this within server.Async", "at", at)
			}
			return
		}
		if !more {
			return
		}
	}
}

// ---- the methods of sql.DB, with a look at where they are used

func (d *DB) look() { d.s.waitsFor("the database") }

// seen looks at an error. If a connection has turned out to be broken, those that rest are probably broken as well (the
// database was restarted), so they are given up, or else each of them would make one more query fail.
func (d *DB) seen(err error) error {
	if errors.Is(err, mysql.ErrInvalidConn) || errors.Is(err, driver.ErrBadConn) {
		d.SetMaxIdleConns(-1)
		d.SetMaxIdleConns(d.Stats().MaxOpenConnections)
	}
	return err
}

func (d *DB) Exec(query string, args ...any) (sql.Result, error) {
	return d.ExecContext(context.Background(), query, args...)
}

func (d *DB) Query(query string, args ...any) (*sql.Rows, error) {
	return d.QueryContext(context.Background(), query, args...)
}

func (d *DB) QueryRow(query string, args ...any) *sql.Row {
	return d.QueryRowContext(context.Background(), query, args...)
}

func (d *DB) Begin() (*sql.Tx, error) { return d.BeginTx(context.Background(), nil) }

func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	d.look()
	r, err := d.DB.ExecContext(ctx, query, args...)
	return r, d.seen(err)
}

func (d *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	d.look()
	r, err := d.DB.QueryContext(ctx, query, args...)
	return r, d.seen(err)
}

func (d *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	d.look()
	r := d.DB.QueryRowContext(ctx, query, args...)
	d.seen(r.Err())
	return r
}

func (d *DB) BeginTx(ctx context.Context, o *sql.TxOptions) (*sql.Tx, error) {
	d.look()
	tx, err := d.DB.BeginTx(ctx, o)
	return tx, d.seen(err)
}

// Transaction does several things that belong together: if f returns an error, none of them has happened. When two
// transactions stand in each other's way, the database ends one of them and f runs again, so f must only touch the database.
func (d *DB) Transaction(f func(tx *sql.Tx) error) (err error) {
	for try := 0; ; try++ {
		if err = d.transact(f); err == nil || try == 4 {
			return err
		}
		var m *mysql.MySQLError
		if !errors.As(err, &m) || m.Number != 1213 && m.Number != 1205 { // deadlock, waited too long
			return err
		}
		time.Sleep(time.Duration(try+1) * 10 * time.Millisecond)
	}
}

func (d *DB) transact(f func(tx *sql.Tx) error) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // does nothing after Commit
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- rows

// Queryer is a DB or a transaction.
type Queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// Rows reads all rows of a query. T is a struct, whose fields have the names of the columns (Money for money, or any name with
// the tag `db:"money"`), or a simple type if there's one column. NULL becomes the zero value.
func Rows[T any](db Queryer, query string, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	typ := reflect.TypeFor[T]()
	var fields [][]int // nil if T is a single value
	if !single(typ) {
		if fields, err = fieldsOf(typ, columns); err != nil {
			return nil, err
		}
	} else if len(columns) != 1 {
		return nil, fmt.Errorf("the query has %d columns, which don't fit into one %s", len(columns), typ)
	}
	var out []T
	into := make([]any, len(columns))
	for rows.Next() {
		var v T
		at := func(i int) reflect.Value {
			if fields == nil {
				return reflect.ValueOf(&v).Elem()
			}
			return reflect.ValueOf(&v).Elem().FieldByIndex(fields[i])
		}
		for i := range columns {
			into[i] = reflect.New(reflect.PointerTo(at(i).Type())).Interface() // a pointer, which NULL leaves nil
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		for i := range columns {
			if p := reflect.ValueOf(into[i]).Elem(); !p.IsNil() {
				at(i).Set(p.Elem())
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Row is Rows for one row. found is false if there's none.
func Row[T any](db Queryer, query string, args ...any) (v T, found bool, err error) {
	all, err := Rows[T](db, query, args...)
	if err != nil || len(all) == 0 {
		return v, false, err
	}
	return all[0], true, nil
}

func single(t reflect.Type) bool {
	return t.Kind() != reflect.Struct || t == reflect.TypeFor[time.Time]() || reflect.PointerTo(t).Implements(reflect.TypeFor[sql.Scanner]())
}

func fieldsOf(t reflect.Type, columns []string) ([][]int, error) {
	byName := map[string][]int{}
	for _, f := range reflect.VisibleFields(t) {
		if !f.IsExported() || f.Anonymous || len(f.Index) > 1 && t.FieldByIndex(f.Index[:1]).Type.Kind() == reflect.Pointer {
			continue
		}
		name := f.Tag.Get("db")
		if name == "" {
			name = f.Name
		}
		byName[strings.ReplaceAll(strings.ToLower(name), "_", "")] = f.Index
	}
	out := make([][]int, len(columns))
	for i, c := range columns {
		var ok bool
		if out[i], ok = byName[strings.ReplaceAll(strings.ToLower(c), "_", "")]; !ok {
			return nil, fmt.Errorf("%s has no field for the column %s", t, c)
		}
	}
	return out, nil
}
