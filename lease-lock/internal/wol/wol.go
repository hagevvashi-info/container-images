// Package wol は Wake on LAN のマジックパケットを作り、ブロードキャストで送る。
package wol

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"syscall"
)

// MagicPacket は MAC アドレス（区切りは : か - か無し）からマジックパケット（0xFF を 6 個、MAC を 16 回）を作る。
func MagicPacket(mac string) ([]byte, error) {
	raw := strings.NewReplacer(":", "", "-", "").Replace(mac)
	addr, err := hex.DecodeString(raw)
	if err != nil || len(addr) != 6 {
		return nil, fmt.Errorf("MAC アドレスの形が違う: %q（6 バイトの 16 進数）", mac)
	}
	return append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(addr, 16)...), nil
}

// Send は packet を dst の UDP の port へ送る。ブロードキャストに送れるよう SO_BROADCAST を付ける。
func Send(dst string, port int, packet []byte) error {
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		}); err != nil {
			return err
		}
		return serr
	}}
	pc, err := lc.ListenPacket(context.Background(), "udp4", ":0")
	if err != nil {
		return err
	}
	defer pc.Close()
	to, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(dst, fmt.Sprint(port)))
	if err != nil {
		return err
	}
	_, err = pc.WriteTo(packet, to)
	return err
}
