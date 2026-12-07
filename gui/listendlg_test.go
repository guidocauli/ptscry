// ptscry-gui - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"reflect"
	"testing"
)

func TestParseFrontendShow(t *testing.T) {
	out := "frontend yes\nlisten 127.0.0.1:2222, %eth0:2222\nbound 127.0.0.1:2222 192.168.1.5:2222\nnote interface wlan0 is down\n" +
		"iface eth0 up 192.168.1.5 fe80::1%eth0\niface lo up 127.0.0.1 ::1\niface wlan0 down\n"
	s, err := parseFrontendShow(out)
	if err != nil {
		t.Fatal(err)
	}
	want := feShow{On: true, Listen: "127.0.0.1:2222, %eth0:2222", Bound: []string{"127.0.0.1:2222", "192.168.1.5:2222"},
		Notes:  []string{"interface wlan0 is down"},
		Ifaces: []feIface{{"eth0", true, []string{"192.168.1.5", "fe80::1%eth0"}}, {"lo", true, []string{"127.0.0.1", "::1"}}, {"wlan0", false, []string{}}}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v\nwant %+v", s, want)
	}
	if _, err := parseFrontendShow("ptscry: unknown part \"frontend\""); err == nil {
		t.Error("an old server's answer accepted")
	}
}

func TestBuildListen(t *testing.T) {
	cases := []struct {
		all         bool
		port        string
		ifs, ads    []string
		extra, want string
	}{
		{true, "2222", []string{"eth0"}, []string{"10.0.0.1"}, "", ":2222"},
		{false, "2300", []string{"eth0"}, []string{"10.0.0.1", "fe80::1%eth1", "::1"}, "", "%eth0:2300,10.0.0.1:2300,[fe80::1%eth1]:2300,[::1]:2300"},
		{false, "2222", nil, nil, "host.example:2400, %wg0:2222", "host.example:2400,%wg0:2222"},
		{false, "2222", nil, nil, "", ""},
	}
	for _, c := range cases {
		if got := buildListen(c.all, c.port, c.ifs, c.ads, c.extra); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestListenDialogFill(t *testing.T) {
	ld := &listenDialog{}
	ld.fill(feShow{Listen: "%eth0:2300, 127.0.0.1:2300, [::1]:2300, 10.9.9.9:2300, myhost:2400",
		Ifaces: []feIface{{"eth0", true, []string{"192.168.1.5"}}, {"lo", true, []string{"127.0.0.1", "::1"}}}})
	if ld.mode.Value != "some" || ld.port.Text() != "2300" || !ld.ifBox["eth0"].Value || !ld.adBox["127.0.0.1"].Value || !ld.adBox["::1"].Value {
		t.Fatalf("fill: mode %s port %s", ld.mode.Value, ld.port.Text())
	}
	if ld.extra.Text() != "10.9.9.9:2300, myhost:2400" {
		t.Errorf("extra %q", ld.extra.Text())
	}
	// what is written back is what was there
	if v := ld.value(); v != "%eth0:2300,127.0.0.1:2300,[::1]:2300,10.9.9.9:2300,myhost:2400" {
		t.Errorf("value %q", v)
	}
	ld.fill(feShow{Listen: ":2222", Ifaces: []feIface{{"lo", true, []string{"127.0.0.1"}}}})
	if ld.mode.Value != "all" || ld.value() != ":2222" {
		t.Errorf("all: %s %q", ld.mode.Value, ld.value())
	}
	for _, p := range []string{"80", "0", "65536", "x", "02222"} {
		if checkFePort(p) == nil {
			t.Errorf("port %s accepted", p)
		}
	}
	if checkFePort("2222") != nil {
		t.Error("2222 refused")
	}
}
