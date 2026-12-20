package managedproxy

import (
	"context"
	"fmt"
	"net"
	"strings"
	"syscall"
	"time"
)

func manualEgressLinks(ctx context.Context, ifaces []net.Interface) (manualLinks, error) {
	links := manualLinks{}
	needHardware := false
	for _, iface := range ifaces {
		suffix, utun := strings.CutPrefix(iface.Name, "utun")
		if !utun {
			needHardware = true
			continue
		}
		if suffix == "" || strings.Trim(suffix, "0123456789") != "" || iface.Flags&net.FlagPointToPoint == 0 || len(iface.HardwareAddr) != 0 {
			continue
		}
		if id := darwinTunnelIdentity(iface.Index); id != "" {
			links[iface.Name] = id
		}
	}
	if !needHardware {
		return links, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	hardware, err := runDarwinNetworksetup(ctx)
	if err != nil {
		return nil, errHostNICUnreadable
	}
	for name := range darwinHardwareNames(string(hardware)) {
		links[name] = ""
	}
	return links, nil
}

// utun numbers are reused. Bind to this link's lifetime, including the
// kernel's last state change. x/net/route omits that field.
func darwinTunnelIdentity(index int) string {
	data, err := syscall.RouteRIB(syscall.NET_RT_IFLIST, index)
	if err != nil {
		return ""
	}
	messages, err := syscall.ParseRoutingMessage(data)
	if err != nil {
		return ""
	}
	for _, msg := range messages {
		link, ok := msg.(*syscall.InterfaceMessage)
		if !ok || int(link.Header.Index) != index || link.Header.Flags&syscall.IFF_POINTOPOINT == 0 {
			continue
		}
		changed := link.Header.Data.Lastchange
		if changed.Sec > 0 {
			return fmt.Sprintf("%d-%d-%d", index, changed.Sec, changed.Usec)
		}
	}
	return ""
}
