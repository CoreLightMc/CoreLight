//go:build linux || windows || darwin || freebsd

package network

import (
	"fmt"
	"net"
	"syscall"
)

func mappedAddress(c *net.UDPConn, port int) string {
	raw, err := c.SyscallConn()
	if err != nil {
		return "N/A"
	}
	result := "N/A"
	raw.Control(func(fd uintptr) {
		only, err := syscall.GetsockoptInt(socketHandle(fd), syscall.IPPROTO_IPV6, syscall.IPV6_V6ONLY)
		if err == nil {
			result = "disabled"
			if only == 0 {
				result = fmt.Sprintf("0.0.0.0:%d", port)
			}
		}
	})
	return result
}
