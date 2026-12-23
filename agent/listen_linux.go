//go:build linux

package main

import (
	"context"
	"net"
	"syscall"
)

const ipv6FreebindOpt = 78 // Linux IPV6_FREEBIND (not defined in stdlib syscall on all arches)

// listenTCP binds a TCP listener with IP_FREEBIND so binding to a container-bridge
// host IP never races Docker bridge initialization and survives bridge recreation.
func listenTCP(ctx context.Context, addr string) (net.Listener, error) {
	lc := net.ListenConfig{
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				if err := syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_FREEBIND, 1); err != nil && err != syscall.ENOPROTOOPT {
					sockErr = err
				}
				_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, ipv6FreebindOpt, 1)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	return lc.Listen(ctx, "tcp", addr)
}
