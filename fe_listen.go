// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// fe_listen.go: where the SSH front-end listens. frontend_listen is a list
// (commas or spaces) of
//
//	HOST:PORT      an address (127.0.0.1:2222, [2001:db8::1]:2222) or a name
//	:PORT          every address of the computer (IPv4 and IPv6)
//	%IFACE:PORT    every address of a network interface (%eth0:2222), read
//	               again every minute: a new or changed address (DHCP, SLAAC)
//	               is followed without a reload
//
// The monitor turns the list into addresses (resolveListen) and gives them to
// the front-end, which binds them all before its sandbox closes.

package main

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const maxListen = 32

// listenEntry is one item of frontend_listen; iface is set for %IFACE:PORT.
type listenEntry struct {
	host, iface, port string
}

func (e listenEntry) String() string {
	if e.iface != "" {
		return "%" + e.iface + ":" + e.port
	}
	return net.JoinHostPort(e.host, e.port)
}

// wildcard: the entry takes every address of the computer.
func (e listenEntry) wildcard() bool {
	return e.iface == "" && (e.host == "" || e.host == "0.0.0.0" || e.host == "::")
}

var errNoListenAddr = errors.New("frontend_listen: no address to listen on now")

func validIfaceName(s string) bool {
	if s == "" || len(s) > 15 {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == '/' || r == '%' || r == ',' || r == 0x7f || r > 0x7e {
			return false
		}
	}
	return true
}

// parseListen reads frontend_listen. Duplicates are dropped; an entry for
// every address (":PORT") cannot share its port with other entries (the
// kernel would refuse the second bind).
func parseListen(val string) ([]listenEntry, error) {
	f := strings.FieldsFunc(val, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	if len(f) == 0 {
		return nil, errors.New("frontend_listen is empty (e.g. :2222)")
	}
	if len(f) > maxListen {
		return nil, fmt.Errorf("frontend_listen: at most %d entries", maxListen)
	}
	var out []listenEntry
	seen := map[string]bool{}
	for _, it := range f {
		var e listenEntry
		if strings.HasPrefix(it, "%") {
			i := strings.LastIndexByte(it, ':')
			if i < 0 {
				return nil, fmt.Errorf("frontend_listen %q: an interface wants %%NAME:PORT (e.g. %%eth0:2222)", it)
			}
			e.iface, e.port = it[1:i], it[i+1:]
			if !validIfaceName(e.iface) {
				return nil, fmt.Errorf("frontend_listen %q: not an interface name", it)
			}
		} else {
			h, p, err := net.SplitHostPort(it)
			if err != nil {
				return nil, fmt.Errorf("frontend_listen %q: must be HOST:PORT, :PORT or %%INTERFACE:PORT (e.g. :2222)", it)
			}
			e.host, e.port = h, p
			if strings.Contains(h, "/") {
				return nil, fmt.Errorf("frontend_listen %q: not an address", it)
			}
			if ip, zone, ok := strings.Cut(h, "%"); ok { // only IPv6 has a zone (fe80::1%eth0)
				if a := net.ParseIP(ip); a == nil || a.To4() != nil || !validIfaceName(zone) {
					return nil, fmt.Errorf("frontend_listen %q: not an address", it)
				}
			}
		}
		n, err := strconv.Atoi(e.port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != e.port {
			return nil, fmt.Errorf("frontend_listen %q: the port must be a number 1..65535", it)
		}
		if seen[e.String()] {
			continue
		}
		seen[e.String()] = true
		out = append(out, e)
	}
	for _, a := range out {
		if !a.wildcard() {
			continue
		}
		for _, b := range out {
			if b != a && b.port == a.port {
				return nil, fmt.Errorf("frontend_listen: %s already takes every address on port %s, %s is not possible with it", a, a.port, b)
			}
		}
	}
	return out, nil
}

func formatListen(es []listenEntry) string {
	s := make([]string, len(es))
	for i, e := range es {
		s[i] = e.String()
	}
	return strings.Join(s, ", ")
}

// listenPorts are the ports of the list, in order, once each.
func listenPorts(es []listenEntry) []string {
	var ps []string
	for _, e := range es {
		if !slices.Contains(ps, e.port) {
			ps = append(ps, e.port)
		}
	}
	return ps
}

// ifaceAddrs are the addresses of an interface that can be bound: an IPv6
// link-local one with its zone. A down interface has none.
func ifaceAddrs(ifc net.Interface) []string {
	if ifc.Flags&net.FlagUp == 0 {
		return nil
	}
	as, err := ifc.Addrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range as {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.String()
		if n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
			ip += "%" + ifc.Name
		}
		out = append(out, ip)
	}
	return out
}

var listInterfaces = net.Interfaces // tests

// resolveListen gives the addresses to bind (HOST:PORT each) and notes on the
// interfaces that give none now. No address at all is errNoListenAddr.
func resolveListen(es []listenEntry) (addrs, notes []string, err error) {
	var ifs []net.Interface
	for _, e := range es {
		if e.iface != "" && ifs == nil {
			if ifs, err = listInterfaces(); err != nil {
				return nil, nil, fmt.Errorf("network interfaces: %w", err)
			}
		}
	}
	seen := map[string]bool{}
	add := func(a string) {
		if !seen[a] {
			seen[a] = true
			addrs = append(addrs, a)
		}
	}
	for _, e := range es {
		if e.iface == "" {
			add(e.String())
			continue
		}
		var found *net.Interface
		for i := range ifs {
			if ifs[i].Name == e.iface {
				found = &ifs[i]
			}
		}
		switch {
		case found == nil:
			notes = append(notes, "interface "+e.iface+" does not exist")
		case found.Flags&net.FlagUp == 0:
			notes = append(notes, "interface "+e.iface+" is down")
		default:
			ips := ifaceAddrs(*found)
			if len(ips) == 0 {
				notes = append(notes, "interface "+e.iface+" has no address")
			}
			for _, ip := range ips {
				add(net.JoinHostPort(ip, e.port))
			}
		}
	}
	if len(addrs) == 0 {
		return nil, notes, fmt.Errorf("%w (%s)", errNoListenAddr, strings.Join(notes, "; "))
	}
	return addrs, notes, nil
}

// listenHasIface: the list names an interface (its addresses are read again
// every minute).
func listenHasIface(val string) bool {
	es, err := parseListen(val)
	if err != nil {
		return false
	}
	for _, e := range es {
		if e.iface != "" {
			return true
		}
	}
	return false
}

// interfacesReport is what "setup frontend show" prints about the network
// interfaces: "iface NAME up|down ADDR..." one per line, in name order.
func interfacesReport() []string {
	ifs, err := listInterfaces()
	if err != nil {
		return []string{"iface-error " + err.Error()}
	}
	sort.Slice(ifs, func(i, j int) bool { return ifs[i].Name < ifs[j].Name })
	var out []string
	for _, ifc := range ifs {
		st := "up"
		if ifc.Flags&net.FlagUp == 0 {
			st = "down"
		}
		var ips []string
		if as, err := ifc.Addrs(); err == nil {
			for _, a := range as {
				if n, ok := a.(*net.IPNet); ok {
					ip := n.IP.String()
					if n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
						ip += "%" + ifc.Name
					}
					ips = append(ips, ip)
				}
			}
		}
		out = append(out, strings.TrimSpace("iface "+ifc.Name+" "+st+" "+strings.Join(ips, " ")))
	}
	return out
}
