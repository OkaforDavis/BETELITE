package services

import "testing"

func TestServerIPKnown(t *testing.T) {
	if (ServerIP{}).Known() {
		t.Fatal("a new address isn't known")
	}
	if !(ServerIP{OK: 1}).Known() || !(ServerIP{Added: true}).Known() {
		t.Fatal("worked or added addresses are known")
	}
	if (ServerIP{Refused: 3}).Known() {
		t.Fatal("refused addresses aren't known")
	}
}
