package remote

import (
	"cmp"
	"net"
	"net/netip"
	"slices"
	"strings"
)

// LAN binds one explicitly chosen interface. Prefix preserves the local address
// rather than just the network, so a DHCP change invalidates the permission.
type LAN struct {
	Name   string
	Index  int
	Prefix netip.Prefix
}

func (l LAN) IP() string { return l.Prefix.Addr().String() }
func (l LAN) Allows(ip string) bool {
	a, err := netip.ParseAddr(ip)
	p := l.Prefix
	if err != nil || !a.Is4() || !a.IsPrivate() || a == p.Addr() || !p.Contains(a) || p.Bits() < 8 || p.Bits() > 30 {
		return false
	}
	if a == p.Masked().Addr() {
		return false
	}
	return p.Contains(a.Next()) // exclude the directed broadcast
}

func LANs(exclude string) []LAN {
	ifs, _ := net.Interfaces()
	var list []LAN
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, addr := range addrs {
			p, err := netip.ParsePrefix(addr.String())
			if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Addr().String() == exclude || p.Bits() < 8 || p.Bits() > 30 {
				continue
			}
			if strings.Contains(strings.ToLower(i.Name), "easytier") {
				continue
			}
			list = append(list, LAN{i.Name, i.Index, p})
		}
	}
	// Prefer a physical interface in the picker, while keeping virtual LANs selectable.
	priority := func(l LAN) int {
		name := strings.ToLower(l.Name)
		for _, prefix := range []string{"vethernet", "vmware", "virtualbox", "hyper-v", "wsl"} {
			if strings.HasPrefix(name, prefix) {
				return 1
			}
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b LAN) int { return cmp.Compare(priority(a), priority(b)) })
	return list
}

func (l LAN) Current() bool { return slices.Contains(LANs(""), l) }
func MatchLAN(list []LAN, ip string) (LAN, bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.Is4() || !a.IsPrivate() {
		return LAN{}, false
	}
	best := LAN{}
	for _, l := range list {
		if ip == l.IP() {
			return LAN{}, false
		}
		if l.Prefix.Contains(a) && l.Prefix.Bits() > best.Prefix.Bits() {
			best = l
		}
	}
	return best, best.Allows(ip)
}
