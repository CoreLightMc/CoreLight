package advice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"gopkg.in/yaml.v3"
)

func TestFor(t *testing.T) {
	a, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, used := net.ListenPacket("udp4", a.LocalAddr().String())
	_, foreign := net.ListenPacket("udp4", "203.0.113.7:0")
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := l.Addr().String()
	l.Close()
	_, refused := net.Dial("tcp4", nobody)
	bad := yaml.Unmarshal([]byte("a:\n\t- b"), &struct{}{})
	_, missing := os.Open(filepath.Join(t.TempDir(), "x"))
	for _, c := range []struct {
		err  error
		part string
	}{
		{fmt.Errorf("listen: %w", used), "another program already uses this port"},
		{foreign, "server-ip"},
		{refused, "nothing answers"},
		{bad, "YAML"},
		{errors.New("world w: level.dat is cut off"), "level.dat_old"},
		{errors.New("world w: open world worlds/w: file missing [file=MANIFEST-000000]"), "backup"},
		{fmt.Errorf("bans.json: %w", json.Unmarshal([]byte("[{"), &[]int{})), "JSON"},
		{fmt.Errorf("x: %w", fs.ErrPermission), "may not use"},
		{errors.New("write x: no space left on device"), "DISK IS FULL"},
		{errors.New("go build: signal: killed"), "NO MEMORY"},
		{&mysql.MySQLError{Number: 1045}, "user or password"},
		{&mysql.MySQLError{Number: 1146}, ""},
		{&net.DNSError{Name: "nowhere.invalid", Err: "no such host", IsNotFound: true}, "nowhere.invalid"},
		{errors.New("NOAUTH Authentication required."), "Redis"},
		{context.DeadlineExceeded, "in time"},
		{missing, ""},
		{errors.New("a mistake of a plugin"), ""},
		{nil, ""},
	} {
		if got := For(c.err); c.part == "" && got != "" || !strings.Contains(got, c.part) {
			t.Errorf("%v: %q", c.err, got)
		}
	}
}
