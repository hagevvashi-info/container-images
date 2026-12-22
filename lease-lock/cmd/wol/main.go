// wol は Wake on LAN のマジックパケットを UDP の 9 番に送る。
//
//	wol --mac AA:BB:CC:DD:EE:FF --broadcast 192.168.0.255
//
// 取りこぼしに備えて、--broadcast の宛先と 255.255.255.255 へ、1 秒おきに 3 回ずつ送る。
// LAN のブロードキャストに届けるには、ホストのネットワークで動かす（Kubernetes なら hostNetwork の Pod）。
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/hagevvashi-info/container-images/lease-lock/internal/wol"
)

func main() {
	mac := flag.String("mac", "", "起こす機械の MAC アドレス（必須）")
	broadcast := flag.String("broadcast", "", "LAN のブロードキャストアドレス（必須）")
	count := flag.Int("count", 3, "送る回数")
	flag.Parse()
	if *mac == "" || *broadcast == "" {
		fmt.Fprintln(os.Stderr, "--mac と --broadcast を指定してください")
		os.Exit(2)
	}
	packet, err := wol.MagicPacket(*mac)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for i := range *count {
		for _, dst := range []string{*broadcast, "255.255.255.255"} {
			if err := wol.Send(dst, 9, packet); err != nil {
				fmt.Fprintf(os.Stderr, "%s に送れなかった: %v\n", dst, err)
				os.Exit(1)
			}
		}
		fmt.Printf("マジックパケットを送った（%d 回目）\n", i+1)
		if i+1 < *count {
			time.Sleep(time.Second)
		}
	}
}
