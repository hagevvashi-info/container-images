package wol

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestMagicPacket(t *testing.T) {
	mac := []byte{0x00, 0x11, 0x22, 0xaa, 0xbb, 0xcc}
	want := append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(mac, 16)...)
	for _, s := range []string{"00:11:22:aa:bb:cc", "00-11-22-AA-BB-CC", "001122aabbcc"} {
		got, err := MagicPacket(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if len(got) != 102 || !bytes.Equal(got, want) {
			t.Errorf("%s: パケットが違う", s)
		}
	}
	for _, s := range []string{"", "00:11:22:aa:bb", "00:11:22:aa:bb:cc:dd", "zz:11:22:aa:bb:cc"} {
		if _, err := MagicPacket(s); err == nil {
			t.Errorf("%q を受け付けた", s)
		}
	}
}

func TestSendDeliversPacket(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Skip("UDP を開けない:", err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	p, _ := MagicPacket("00:11:22:aa:bb:cc")
	if err := Send("127.0.0.1", port, p); err != nil {
		t.Fatal(err)
	}
	_ = pc.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 200)
	n, _, err := pc.ReadFrom(buf)
	if err != nil || !bytes.Equal(buf[:n], p) {
		t.Fatalf("届いたものが違う: %d %v", n, err)
	}
}
