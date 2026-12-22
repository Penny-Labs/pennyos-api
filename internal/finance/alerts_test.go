package finance

import (
	"strings"
	"testing"
)

func TestAlertStateByViewAndMode(t *testing.T) {
	f := newFixture(t)
	f.feature("household", true)
	const path = "alert-state"
	once := strings.Repeat("ab", 32)
	later := strings.Repeat("cd", 32)
	expired := strings.Repeat("ef", 32)
	initial := alertState{Hidden: map[string]string{once: "", later: "2090-01-01", expired: "2000-01-01"}}
	saved := decode[alertState](t, f.request("PUT", path, initial, 200))
	f.request("PUT", path, initial, 409)
	if v, ok := saved.Hidden[once]; !ok || v != "" || saved.Hidden[later] != "2090-01-01" || saved.Version != 1 || len(saved.Hidden) != 2 {
		t.Fatal("expected one dismissed and one snoozed alert")
	}
	for _, other := range []*fixture{f.with("mode=fixture"), f.with("views=household"), f.with("views=personal,household"), f.anotherWorkspace()} {
		if got := decode[alertState](t, other.request("GET", path, nil, 200)); len(got.Hidden) != 0 || got.Version != 0 {
			t.Fatal("alert state crossed workspace, sample or view boundary")
		}
	}
	for _, bad := range []map[string]string{nil, {"alert": ""}, {strings.Repeat("z", 64): ""}, {once: "2026-02-30"}} {
		f.request("PUT", path, alertState{Version: 1, Hidden: bad}, 400)
	}
	got := decode[alertState](t, f.request("GET", path, nil, 200))
	if len(got.Hidden) != 2 || got.Version != 1 {
		t.Fatal("saved preferences changed")
	}
	delete(got.Hidden, once)
	f.request("PUT", path, got, 200)
	if got = decode[alertState](t, f.request("GET", path, nil, 200)); len(got.Hidden) != 1 || got.Version != 2 || got.Hidden[later] != "2090-01-01" {
		t.Fatal("restoring one alert affected another")
	}
}
