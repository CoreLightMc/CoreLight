package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetherNetSettings(t *testing.T) {
	try := func(yml string) (Config, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "corelight.yml"), []byte(yml), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadConfig(dir)
	}
	c, err := try("debug: false\n") // written before there was NetherNet
	if err != nil || len(c.Transports) != 1 || c.Transports[0] != "raknet" {
		t.Fatalf("%v %v", c.Transports, err)
	}
	if c, err = try(defaultYAML); err != nil || len(c.Transports) != 1 || c.NetherNet.Port != 19132 || c.NetherNet.minPort != 19133 || c.NetherNet.maxPort != 19133 {
		t.Fatalf("%+v %v", c.NetherNet, err)
	}
	if c, err = try("transports: [nethernet]\nnethernet: {port: 80, udp-ports: 20000-20999, addresses: [1.2.3.4]}\n"); err != nil || c.NetherNet.Port != 80 || c.NetherNet.minPort != 20000 || c.NetherNet.maxPort != 20999 {
		t.Fatalf("%+v %v", c.NetherNet, err)
	}
	for yml, word := range map[string]string{
		"transports: []": "transports", "transports: [rakent]": "rakent", "nethernet: {udp-ports: 5-2}": "udp-ports", "nethernet: {udp-ports: x}": "udp-ports",
		"nethernet: {port: 70000}": "port", "nethernet: {certificate: a.pem}": "certificate", "nethernet: {addresses: [example.com]}": "addresses",
	} {
		if _, err := try(yml + "\n"); err == nil || !strings.Contains(err.Error(), word) {
			t.Errorf("%s: %v", yml, err)
		}
	}
}
