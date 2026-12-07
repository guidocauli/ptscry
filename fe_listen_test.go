// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"errors"
	"net"
	"strings"
	"testing"
)

func TestParseListen(t *testing.T) {
	good := map[string]string{
		":2222":                               ":2222",
		"127.0.0.1:2222":                      "127.0.0.1:2222",
		"127.0.0.1:2222,  [::1]:2222":         "127.0.0.1:2222, [::1]:2222",
		"%eth0:2222 %wlan0:2222":              "%eth0:2222, %wlan0:2222",
		"127.0.0.1:2222,127.0.0.1:2222":       "127.0.0.1:2222",
		"[fe80::1%eth0]:2222":                 "[fe80::1%eth0]:2222",
		"localhost:2222":                      "localhost:2222",
		":2222, 10.0.0.1:2223":                ":2222, 10.0.0.1:2223",
		"0.0.0.0:2222":                        "0.0.0.0:2222",
		"%br-lan.10:2222":                     "%br-lan.10:2222",
		"10.0.0.1:2222, %eth0:2222, :2224":    "10.0.0.1:2222, %eth0:2222, :2224",
		"\t192.168.1.5:2222,\t192.168.1.6:22": "192.168.1.5:2222, 192.168.1.6:22",
	}
	for in, want := range good {
		es, err := parseListen(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := formatListen(es); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
		// what is written back is read back the same
		es2, err := parseListen(formatListen(es))
		if err != nil || formatListen(es2) != want {
			t.Errorf("%q: round trip %q %v", in, formatListen(es2), err)
		}
	}
	bad := []string{"", " , ", "nonsense", "2222", ":0", ":65536", ":ssh", ":02222", "%:2222", "%eth0", "%eth0:x",
		"%a/b:2222", "%averyveryverylongname:2222", ":2222, 127.0.0.1:2222", "0.0.0.0:2222, [::]:2222",
		"[::]:2222, %eth0:2222", "1.2.3.4%x:22", "a/b:22"}
	for _, in := range bad {
		if es, err := parseListen(in); err == nil {
			t.Errorf("%q accepted: %v", in, formatListen(es))
		}
	}
	if _, err := parseListen(strings.Repeat("127.0.0.1:1,", 33)); err == nil {
		// duplicates are dropped after the count: 33 items are too many anyway
		t.Error("33 entries accepted")
	}
}

func TestResolveListen(t *testing.T) {
	old := listInterfaces
	defer func() { listInterfaces = old }()
	// the loopback interface exists everywhere: use the real one
	ifs, err := net.Interfaces()
	if err != nil {
		t.Skip(err)
	}
	lo := ""
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 && i.Flags&net.FlagUp != 0 {
			lo = i.Name
		}
	}
	if lo == "" {
		t.Skip("no loopback interface")
	}
	es, _ := parseListen("%" + lo + ":2222, 10.9.8.7:2223, %nosuchif0:2222")
	addrs, notes, err := resolveListen(es)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(addrs, "127.0.0.1:2222") || !contains(addrs, "10.9.8.7:2223") {
		t.Errorf("addrs %v", addrs)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "nosuchif0 does not exist") {
		t.Errorf("notes %v", notes)
	}
	es, _ = parseListen("%nosuchif0:2222")
	if _, _, err := resolveListen(es); !errors.Is(err, errNoListenAddr) {
		t.Errorf("no address: %v", err)
	}
	listInterfaces = func() ([]net.Interface, error) { return []net.Interface{{Name: "eth9", Flags: 0}}, nil }
	es, _ = parseListen("%eth9:2222, :2224")
	addrs, notes, err = resolveListen(es)
	if err != nil || len(addrs) != 1 || addrs[0] != ":2224" || len(notes) != 1 || !strings.Contains(notes[0], "down") {
		t.Errorf("down interface: %v %v %v", addrs, notes, err)
	}
	if !listenHasIface("%eth9:2222") || listenHasIface(":2222") {
		t.Error("listenHasIface")
	}
}

func TestAdminSetupValues(t *testing.T) {
	for in, want := range map[string]string{"users keys": "users keys", "keys, users": "users keys", "frontend": "frontend",
		"frontend users keys": "users keys frontend", "no": "no", "none": "no", "keys": "keys"} {
		var c config
		if err := c.set("admin_setup", in, false); err != nil || c.AdminSetup != want {
			t.Errorf("%q: %q %v", in, c.AdminSetup, err)
		}
	}
	for _, in := range []string{"", "all", "users no", "frontends"} {
		var c config
		if err := c.set("admin_setup", in, false); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}
