package state

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slymanmrcan/salter/internal/provider"
)

func TestLoadMissingIsEmpty(t *testing.T) {
	st, err := Load(filepath.Join(t.TempDir(), "yok.json"))
	if err != nil || len(st.Changes) != 0 || st.Version != Version {
		t.Errorf("%+v %v", st, err)
	}
}

func TestRecordKeepsFirstBefore(t *testing.T) {
	st := &State{Version: Version}
	st.Record(Change{ID: "brew:caddy", Action: provider.Stop, Before: provider.Running, Profile: "odak"})
	st.Record(Change{ID: "orbstack", Action: provider.Stop, Before: provider.Running})
	st.Record(Change{ID: "brew:caddy", Action: provider.Start, Before: provider.Stopped, Profile: "dev"})
	if len(st.Changes) != 2 {
		t.Fatalf("%+v", st.Changes)
	}
	c := st.Changes[0]
	if c.Before != provider.Running || c.Action != provider.Start || c.Profile != "dev" {
		t.Errorf("ilk önceki durum korunmalı: %+v", c)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "salter", "state.json")
	st := &State{Version: Version}
	at := time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)
	st.Record(Change{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Stop, Before: provider.Running, At: at})
	if err := st.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || len(got.Changes) != 1 || got.Changes[0] != st.Changes[0] {
		t.Errorf("%+v %v", got, err)
	}
	fi, _ := os.Stat(filepath.Dir(p))
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("dizin izni %v", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Errorf("geçici dosya kalmamalı: %v", ents)
	}
}

func TestLoadCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(p, []byte("{bozuk"), 0o600)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "bozuk") {
		t.Errorf("err = %v", err)
	}
	os.WriteFile(p, []byte(`{"version":99}`), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("bilinmeyen sürüm hata vermeli")
	}
}

func TestArchiveDoesNotOverwriteSameSecond(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	now := time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)

	st1 := &State{Version: Version}
	st1.Record(Change{ID: "brew:caddy", Action: provider.Stop, Before: provider.Running, At: now})
	a1, err := st1.Archive(p, now)
	if err != nil {
		t.Fatal(err)
	}

	st2 := &State{Version: Version}
	st2.Record(Change{ID: "brew:mailpit", Action: provider.Start, Before: provider.Stopped, At: now})
	a2, err := st2.Archive(p, now)
	if err != nil {
		t.Fatal(err)
	}

	if a1 == a2 {
		t.Fatalf("aynı saniyede aynı arşiv yolu dönmemeli: %s", a1)
	}
	if !strings.HasSuffix(a2, "-2.json") {
		t.Errorf("ikinci arşiv -2.json olmalı: %s", a2)
	}
	got1, err := Load(a1)
	if err != nil || len(got1.Changes) != 1 || got1.Changes[0].ID != "brew:caddy" {
		t.Errorf("ilk arşiv bozulmamalı: %+v %v", got1, err)
	}
	got2, err := Load(a2)
	if err != nil || len(got2.Changes) != 1 || got2.Changes[0].ID != "brew:mailpit" {
		t.Errorf("ikinci arşiv hatalı: %+v %v", got2, err)
	}
}

func TestUpdateConcurrentPreservesAllChanges(t *testing.T) {
	p := filepath.Join(t.TempDir(), "salter", "state.json")
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := Update(p, func(st *State) error {
				st.Record(Change{
					ID:     fmt.Sprintf("brew:svc-%d", i),
					Source: "brew",
					Name:   fmt.Sprintf("svc-%d", i),
					Action: provider.Stop,
					Before: provider.Running,
				})
				return nil
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Changes) != n {
		t.Fatalf("tüm eşzamanlı kayıtlar korunmalı: %d != %d", len(got.Changes), n)
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Errorf("fazladan kilit/geçici dosya kalmamalı: %v", ents)
	}
}

func TestStateEqual(t *testing.T) {
	at := time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)
	a := &State{Version: Version, Changes: []Change{{ID: "brew:caddy", Action: provider.Stop, Before: provider.Running, At: at}}}
	b := &State{Version: Version, Changes: []Change{{ID: "brew:caddy", Action: provider.Stop, Before: provider.Running, At: at.In(time.FixedZone("TRT", 3*3600))}}}
	if !a.Equal(b) {
		t.Error("aynı zaman anı farklı saat diliminde de eşit sayılmalı")
	}
	b.Changes[0].Before = provider.Stopped
	if a.Equal(b) {
		t.Error("farklı Before eşit olmamalı")
	}
}
