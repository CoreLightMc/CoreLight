//go:build wasip1

package corelight

import "unsafe"

//go:wasmimport corelight_v1 result
func hostResult(to unsafe.Pointer, length uint32)

var (
	message []byte
	answer  []byte // the server reads it after the call
)

//go:wasmexport corelight_v1_buffer
func buffer(size uint32) uint32 {
	message = make([]byte, size)
	return uint32(uintptr(unsafe.Pointer(&message[0])))
}

//go:wasmexport corelight_v1_dispatch
func dispatch(kind, id, length uint32) uint64 {
	out := handle(kind, id, message[:length])
	if len(out) == 0 {
		return 0
	}
	answer = out
	return uint64(uintptr(unsafe.Pointer(&out[0])))<<32 | uint64(len(out))
}
