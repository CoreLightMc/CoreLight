//go:build !linux && !windows && !darwin && !freebsd

package network

import "net"

func mappedAddress(*net.UDPConn, int) string { return "N/A" }
