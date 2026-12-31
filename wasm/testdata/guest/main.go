// A module for the tests of package wasm. It talks to the host without the SDK.
package main

import (
	"os"
	"runtime"
	"time"
	"unsafe"
)

//go:wasmimport corelight_v1 echo
func echo(args unsafe.Pointer, length uint32, result unsafe.Pointer, room uint32) int32

//go:wasmimport corelight_v1 nest
func nest(args unsafe.Pointer, length uint32, result unsafe.Pointer, room uint32) int32

//go:wasmimport corelight_v1 result
func result(to unsafe.Pointer, length uint32)

var (
	in, out []byte
	started = 0
	hoard   [][]byte
	sum     int
	keep    [][]byte
)

func init() { started = 7 }

//go:wasmexport corelight_v1_buffer
func buffer(size uint32) uint32 {
	in = make([]byte, size)
	return uint32(uintptr(unsafe.Pointer(&in[0])))
}

func call(f func(unsafe.Pointer, uint32, unsafe.Pointer, uint32) int32, args []byte) ([]byte, bool) {
	// Not on the stack: a call that lies on top of this one can move that. The SDK takes care of it.
	room := make([]byte, 16)
	keep = append(keep, args, room)
	defer func() { keep = keep[:len(keep)-2] }()
	var at unsafe.Pointer
	if len(args) > 0 {
		at = unsafe.Pointer(&args[0])
	}
	n := f(at, uint32(len(args)), unsafe.Pointer(&room[0]), uint32(len(room)))
	ok := n >= 0
	if !ok {
		n = -n - 1
	}
	if int(n) > len(room) {
		room = make([]byte, n)
		result(unsafe.Pointer(&room[0]), uint32(n))
	}
	return room[:n], ok
}

//go:noinline
func deeper(n int) int { return deeper(n+1) + 1 }

//go:wasmexport corelight_v1_dispatch
func dispatch(kind, id, length uint32) uint64 {
	message := append([]byte(nil), in[:length]...)
	out = nil
	switch kind {
	case 0: // gives back what it got
		out = append(message, byte(started))
	case 1: // through the host
		b, ok := call(echo, message)
		out = b
		if !ok {
			out = append([]byte("error: "), b...)
		}
	case 2:
		for {
		}
	case 3:
		deeper(0)
	case 4:
		for {
			hoard = append(hoard, make([]byte, 1<<20))
		}
	case 5:
		panic("oh no")
	case 6:
		var p *[1 << 30]byte
		p[len(p)-int(id)-1] = 1
	case 7:
		os.Exit(3)
	case 8:
		b, _ := call(nest, message)
		out = b
	case 9: // makes a lot of garbage, so that the collector runs
		for i := range 200000 {
			sum += len(make([]byte, 1000+i%7))
		}
		runtime.GC()
		out = []byte{byte(len(message))}
	case 10:
		for i := range int(id) {
			sum += i ^ sum
		}
	case 11:
		println("a line")
		_, err := os.ReadFile("/etc/passwd")
		out = []byte(err.Error())
	case 12:
		m := map[int]int{}
		for i := range int(id) {
			m[i%5000] += i
		}
	case 13: // the host has no way to sleep, so it's a loop
		time.Sleep(time.Hour)
	}
	if len(out) == 0 {
		return 0
	}
	return uint64(uintptr(unsafe.Pointer(&out[0])))<<32 | uint64(len(out))
}

func main() {}
