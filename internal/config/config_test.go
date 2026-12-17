package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "yok.yaml"))
	if err != nil || !reflect.DeepEqual(c, Default()) {
		t.Errorf("c=%+v err=%v", c, err)
	}
}

func TestLoadDurations(t *testing.T) {
	c, err := Load(write(t, "refresh_interval: 5s\nlogin_items_interval: 10m\nprofiles: {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.RefreshInterval != 5*time.Second || c.LoginItemsInterval != 10*time.Minute {
		t.Errorf("%+v", c)
	}
	// Yalnızca bir alan verilirse diğeri varsayılan kalır.
	c, _ = Load(write(t, "refresh_interval: 2s\n"))
	if c.LoginItemsInterval != Default().LoginItemsInterval {
		t.Errorf("%+v", c)
	}
}

func TestLoadInvalid(t *testing.T) {
	for _, s := range []string{"refresh_interval: 100ms\n", "refresh_interval: [\n", "refresh_interval: hızlı\n"} {
		c, err := Load(write(t, s))
		if err == nil {
			t.Errorf("%q için hata bekleniyordu", s)
		}
		if !reflect.DeepEqual(c, Default()) {
			t.Errorf("hatada varsayılan dönmeli: %+v", c)
		}
	}
}

func TestConfirmDefaultsTrue(t *testing.T) {
	c, _ := Load(write(t, "refresh_interval: 2s\n"))
	if !c.Confirm {
		t.Error("confirm varsayılanı true olmalı")
	}
	c, err := Load(write(t, "confirm: false\n"))
	if err != nil || c.Confirm {
		t.Errorf("c=%+v err=%v", c, err)
	}
}

func TestProfiles(t *testing.T) {
	c, err := Load(write(t, "profiles:\n  odak:\n    description: d\n    stop: [orbstack, brew:caddy]\n  dev:\n    start: [caddy]\n"))
	if err != nil {
		t.Fatal(err)
	}
	ps := c.ProfileList()
	if len(ps) != 2 || ps[0].Name != "dev" || ps[1].Name != "odak" || len(ps[1].Stop) != 2 || ps[1].Description != "d" {
		t.Errorf("%+v", ps)
	}
}

func TestProfilesInvalid(t *testing.T) {
	for in, sub := range map[string]string{
		"profiles:\n  bos: {}\n":                           "boş",
		"profiles:\n  x:\n    start: [a]\n    stop: [a]\n": "hem start hem stop",
		"profiles:\n  x:\n    stop: [a, a]\n":              "iki kez",
		"profiles:\n  x:\n    stop: ['']\n":                "boş hedef",
		"profiles:\n  'a b':\n    stop: [a]\n":             "geçersiz",
	} {
		_, err := Load(write(t, in))
		if err == nil || !strings.Contains(err.Error(), sub) {
			t.Errorf("%q: %v (%q bekleniyordu)", in, err, sub)
		}
	}
}

func TestExampleIsValidAndNeverOverwrites(t *testing.T) {
	p := filepath.Join(t.TempDir(), "salter", "config.yaml")
	if err := WriteExample(p); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatalf("örnek geçerli olmalı: %v %+v", err, c)
	}
	if len(c.Profiles) != 0 {
		t.Fatalf("örnek config varsayılan olarak etkin profil içermemeli (kazara orbstack durdurulmasın): %+v", c.Profiles)
	}
	os.WriteFile(p, []byte("confirm: false\n"), 0o644)
	if err := WriteExample(p); err == nil || !strings.Contains(err.Error(), "üstüne yazılmadı") {
		t.Errorf("err = %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "confirm: false\n" {
		t.Error("mevcut dosyanın üstüne yazıldı!")
	}
}

func TestLoadRejectsUnknownKeysAndExplainsInTurkish(t *testing.T) {
	cases := map[string]struct{ yaml, want string }{
		"üst seviye yazım hatası": {"profils:\n  x:\n    stop: [a]\n", `satır 1: bilinmeyen anahtar "profils"`},
		"profil içinde":           {"profiles:\n  x:\n    strat: [a]\n", `satır 3: bilinmeyen anahtar "strat"`},
		"bozuk süre":              {"refresh_interval: 3x\n", `"3x" geçersiz, beklenen: süre`},
		"bozuk bool":              {"confirm: belki\n", `"belki" geçersiz, beklenen: true ya da false`},
		"söz dizimi":              {"refresh_interval: [\n", "YAML söz dizimi hatası, satır"},
	}
	for name, tc := range cases {
		_, err := Load(write(t, tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v, içermeli: %s", name, err, tc.want)
		}
	}
}

func TestLoadEmptyFileGivesDefaults(t *testing.T) {
	for _, s := range []string{"", "# sadece yorum\n"} {
		c, err := Load(write(t, s))
		if err != nil || !reflect.DeepEqual(c, Default()) {
			t.Errorf("%q: c=%+v err=%v", s, c, err)
		}
	}
}

func TestExampleStillLoads(t *testing.T) {
	if _, err := Load(write(t, Example)); err != nil {
		t.Fatal(err)
	}
}
