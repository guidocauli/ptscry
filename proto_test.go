// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import "testing"

func TestOfferSizeLastWins(t *testing.T) {
	ch := make(chan [2]uint16, 1)
	for i := uint16(1); i <= 50; i++ {
		offerSize(ch, [2]uint16{i, i * 2})
	}
	if got := <-ch; got != [2]uint16{50, 100} {
		t.Fatalf("got %v, want the last size", got)
	}
	select {
	case v := <-ch:
		t.Fatalf("stale size left: %v", v)
	default:
	}
}
