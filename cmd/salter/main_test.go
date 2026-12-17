package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/config"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
	"github.com/slymanmrcan/salter/internal/state"
)

func TestStripGlobal(t *testing.T) {
	rest, dry := stripGlobal([]string{"stop", "--dry-run", "brew:caddy"})
	if !dry || strings.Join(rest, " ") != "stop brew:caddy" {
		t.Errorf("rest=%v dry=%v", rest, dry)
	}
	if _, dry := stripGlobal([]string{"list"}); dry {
		t.Error("dry olmamalı")
	}
}

func TestAskDefaultsToNo(t *testing.T) {
	var w strings.Builder
	for in, want := range map[string]bool{"e\n": true, "evet\n": true, "y\n": true, "\n": false, "h\n": false, "": false, "hayır\n": false} {
		if got := ask(strings.NewReader(in), &w, "? "); got != want {
			t.Errorf("%q → %v", in, got)
		}
	}
}

func TestFindItem(t *testing.T) {
	g := []provider.Group{{Items: []provider.Item{{ID: "brew:mailpit"}, {ID: "brew:caddy"}}}}
	if it, err := findItem(g, "brew:mailpit"); err != nil || it.ID != "brew:mailpit" {
		t.Errorf("%v %v", it, err)
	}
	if _, err := findItem(g, "mail"); err == nil || !strings.Contains(err.Error(), "brew:mailpit") {
		t.Errorf("öneri bekleniyordu: %v", err)
	}
}

func TestParseInterspersed(t *testing.T) {
	for _, args := range [][]string{{"brew:x", "--yes"}, {"--yes", "brew:x"}} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		yes := fs.Bool("yes", false, "")
		pos, err := parseInterspersed(fs, args)
		if err != nil || !*yes || strings.Join(pos, ",") != "brew:x" {
			t.Errorf("%v → pos=%v yes=%v err=%v", args, pos, *yes, err)
		}
	}
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.Bool("yes", false, "")
	if pos, _ := parseInterspersed(fs, []string{"a", "b"}); len(pos) != 2 {
		t.Errorf("iki konumsal: %v", pos)
	}
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
}

func TestUsageErrorsExit2InTurkish(t *testing.T) {
	isolate(t)
	// Hiçbiri provider okumaz ya da komut çalıştırmaz: argüman denetiminde reddedilir.
	cases := map[string]string{
		"foo":                  `bilinmeyen komut "foo"`,
		"--bogus":              "bilinmeyen seçenek --bogus",
		"list --bogus":         "bilinmeyen seçenek -bogus",
		"list extra":           "salter list argüman almaz",
		"stop":                 "kullanım: salter stop <id>",
		"stop a b":             "kullanım: salter stop <id>",
		"start brew:x --bogus": "bilinmeyen seçenek -bogus",
		"profile":              "kullanım: salter profile",
		"profile x":            `bilinmeyen profil komutu "x"`,
		"restore extra":        "kullanım: salter restore",
		"restore --yes=belki":  "geçersiz seçenek",
		"config init x":        "kullanım: salter config init",
		"disable --dry-run":    "kullanım: salter disable <id>",
	}
	for args, want := range cases {
		var out, errw strings.Builder
		code := exitCode(run(strings.Fields(args)), &out, &errw)
		if code != 2 || !strings.Contains(errw.String(), want) || !strings.Contains(errw.String(), "salter help") {
			t.Errorf("%q → code=%d stderr=%q, içermeli: %s", args, code, errw.String(), want)
		}
		if strings.Contains(errw.String(), "flag provided") || strings.Contains(errw.String(), "Usage of") {
			t.Errorf("%q: İngilizce flag çıktısı sızdı: %q", args, errw.String())
		}
	}
}

func TestHelpExits0(t *testing.T) {
	isolate(t)
	for _, args := range []string{"help", "-h", "--help", "list -h", "stop --help", "restore -h", "profile -h", "config -h"} {
		var out, errw strings.Builder
		if code := exitCode(run(strings.Fields(args)), &out, &errw); code != 0 || !strings.Contains(out.String(), "Kullanım:") || errw.Len() != 0 {
			t.Errorf("%q → code=%d out=%d bayt stderr=%q", args, code, out.Len(), errw.String())
		}
	}
}

func TestConfigInitDryRunWritesNothing(t *testing.T) {
	isolate(t)
	var out strings.Builder
	if err := cmdConfig([]string{"init"}, true, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "[dry-run]") {
		t.Errorf("dry-run mesajı bekleniyordu: %q", out.String())
	}
	if _, err := os.Stat(config.Path()); !os.IsNotExist(err) {
		t.Errorf("--dry-run dosya yazmamalı: %v", err)
	}
	// Dosya zaten varsa --dry-run'da da üstüne yazılmadı hatası vermeli.
	if err := config.WriteExample(config.Path()); err != nil {
		t.Fatal(err)
	}
	if err := cmdConfig([]string{"init"}, true, &out); err == nil || !strings.Contains(err.Error(), "üstüne yazılmadı") {
		t.Errorf("mevcut dosya uyarısı bekleniyordu: %v", err)
	}
}

type stubProvider struct {
	name  string
	items []provider.Item
	err   error
	calls int
}

func (s *stubProvider) Name() string                   { return s.name }
func (s *stubProvider) Available(context.Context) bool { return true }
func (s *stubProvider) List(context.Context) ([]provider.Item, error) {
	s.calls++
	return s.items, s.err
}

func TestListSourceSampleAndConfirmJSON(t *testing.T) {
	isolate(t)
	// confirm: false yazıp JSON'a yansıdığını doğrula.
	cfgPath := config.Path()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("confirm: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	brew := &stubProvider{name: provider.SourceBrew, items: []provider.Item{{ID: "brew:caddy", Name: "caddy", Source: provider.SourceBrew, State: provider.Running}}}
	apps := &stubProvider{name: provider.SourceApps, items: []provider.Item{
		{ID: "apps:com.example.Notes", Name: "Notes", Source: provider.SourceApps, Label: "com.example.Notes", State: provider.Running},
		{ID: "apps:com.apple.Finder", Name: "Finder", Source: provider.SourceApps, Label: "com.apple.Finder", State: provider.Running, Protected: true},
	}}

	var out strings.Builder
	if err := runList([]string{"--json", "--source", "apps", "--sample", "0s"}, &out, []provider.Provider{brew, apps}); err != nil {
		t.Fatal(err)
	}
	if brew.calls != 0 || apps.calls != 1 {
		t.Fatalf("yalnızca apps çalışmalı: brew=%d apps=%d", brew.calls, apps.calls)
	}
	var snap snapshot
	if err := json.Unmarshal([]byte(out.String()), &snap); err != nil {
		t.Fatalf("geçersiz JSON: %v\n%s", err, out.String())
	}
	if snap.Confirm {
		t.Errorf("confirm=false bekleniyordu")
	}
	if len(snap.Groups) != 1 || snap.Groups[0].Source != provider.SourceApps || len(snap.Groups[0].Items) != 1 {
		t.Errorf("yalnızca korumasız 1 app dönmeli: %+v", snap.Groups)
	}

	// Geçersiz kaynak veya negatif süre kullanım hatası (çıkış 2) vermeli.
	for _, bad := range [][]string{{"--source", "bilinmeyen"}, {"--sample", "-1s"}} {
		var errw strings.Builder
		if code := exitCode(runList(bad, &out, []provider.Provider{apps}), &out, &errw); code != 2 {
			t.Errorf("%v → code=%d stderr=%q", bad, code, errw.String())
		}
	}
}

func TestActionJSONStopOutcomes(t *testing.T) {
	isolate(t)
	prevDelay := verifyDelay
	verifyDelay = 0
	t.Cleanup(func() { verifyDelay = prevDelay })

	app := provider.Item{ID: "apps:com.example.Notes", Name: "Notes", Source: provider.SourceApps, Label: "com.example.Notes", State: provider.Running}
	apple := provider.Item{ID: "apps:com.apple.Finder", Name: "Finder", Source: provider.SourceApps, Label: "com.apple.Finder", State: provider.Running, Protected: true}

	makeCollector := func(r runner.Runner, dryRun bool, appsStub *stubProvider) func(bool, string) ([]provider.Provider, *action.Executor, []provider.Group) {
		return func(_ bool, _ string) ([]provider.Provider, *action.Executor, []provider.Group) {
			exec := action.New(r, dryRun, action.Self{}, []provider.Provider{&provider.Apps{}})
			groups := []provider.Group{{Source: provider.SourceApps, Available: true, Items: appsStub.items}}
			return []provider.Provider{appsStub}, exec, groups
		}
	}

	// 1. --dry-run + --json: komut çalışmaz, state yazılmaz.
	{
		dry := &runner.DryRun{}
		st := &stubProvider{name: provider.SourceApps, items: []provider.Item{app}}
		var out strings.Builder
		if err := runAction(provider.Stop, []string{"--json", app.ID}, true, strings.NewReader(""), &out, makeCollector(dry, true, st)); err != nil {
			t.Fatal(err)
		}
		var res actionResult
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
			t.Fatal(err)
		}
		if res.Status != "dry_run" || !res.DryRun || len(res.Commands) != 1 || res.Recorded {
			t.Errorf("dry-run JSON: %+v", res)
		}
	}

	// 2. --json ama --yes yok (confirm: true): stdin'de asılı kalmadan hata dönmeli.
	{
		f := runner.NewFake()
		st := &stubProvider{name: provider.SourceApps, items: []provider.Item{app}}
		var out strings.Builder
		err := runAction(provider.Stop, []string{"--json", app.ID}, false, strings.NewReader(""), &out, makeCollector(f, false, st))
		if err == nil || len(f.Calls) != 0 {
			t.Fatalf("onaysız JSON reddedilmeli: err=%v calls=%v", err, f.Calls)
		}
		var res actionResult
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil || res.Status != "error" || !strings.Contains(res.Error, "onay") {
			t.Errorf("onay hatası JSON: %+v %v", res, err)
		}
	}

	// 3. Korumalı öğe: 0 çağrı, JSON error.
	{
		f := runner.NewFake()
		st := &stubProvider{name: provider.SourceApps, items: []provider.Item{apple}}
		var out strings.Builder
		err := runAction(provider.Stop, []string{"--yes", "--json", apple.ID}, false, strings.NewReader(""), &out, makeCollector(f, false, st))
		if err == nil || len(f.Calls) != 0 {
			t.Fatalf("korumalı reddedilmeli: err=%v calls=%v", err, f.Calls)
		}
		var res actionResult
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil || res.Status != "error" {
			t.Errorf("korumalı JSON: %+v %v", res, err)
		}
	}

	// 4. Uygulama gerçekten kapandı -> status: "stopped", state kaydedildi.
	{
		isolate(t)
		f := runner.NewFake()
		f.Set(`osascript -e quit app id "com.example.Notes"`, "", 0)
		// İlk listede var, doğrulamada (List) boş dönüyor.
		st := &stubProvider{name: provider.SourceApps, items: []provider.Item{app}}
		collect := func(_ bool, _ string) ([]provider.Provider, *action.Executor, []provider.Group) {
			exec := action.New(f, false, action.Self{}, []provider.Provider{&provider.Apps{}})
			groups := []provider.Group{{Source: provider.SourceApps, Available: true, Items: []provider.Item{app}}}
			st.items = nil // doğrulama okuması kapandığını görecek
			return []provider.Provider{st}, exec, groups
		}
		var out strings.Builder
		if err := runAction(provider.Stop, []string{"--yes", "--json", app.ID}, false, strings.NewReader(""), &out, collect); err != nil {
			t.Fatal(err)
		}
		var res actionResult
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
			t.Fatal(err)
		}
		if res.Status != "stopped" || !res.Recorded {
			t.Errorf("stopped + recorded bekleniyordu: %+v", res)
		}
		saved, err := state.Load(state.Path())
		if err != nil || len(saved.Changes) != 1 || saved.Changes[0].ID != app.ID {
			t.Errorf("state kaydedilmeliydi: %+v %v", saved, err)
		}
	}

	// 5. Uygulama hâlâ açık (ör. kaydetme sorusu) -> status: "still_running".
	{
		isolate(t)
		f := runner.NewFake()
		f.Set(`osascript -e quit app id "com.example.Notes"`, "", 0)
		st := &stubProvider{name: provider.SourceApps, items: []provider.Item{app}}
		var out strings.Builder
		if err := runAction(provider.Stop, []string{"--yes", "--json", app.ID}, false, strings.NewReader(""), &out, makeCollector(f, false, st)); err != nil {
			t.Fatal(err)
		}
		var res actionResult
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
			t.Fatal(err)
		}
		if res.Status != "still_running" || res.NowState != provider.Running {
			t.Errorf("still_running bekleniyordu: %+v", res)
		}
	}

	// 6. Doğrulama sırasında apps listesi hata verirse -> "stopped" değil "unverified".
	{
		isolate(t)
		f := runner.NewFake()
		f.Set(`osascript -e quit app id "com.example.Notes"`, "", 0)
		st := &stubProvider{name: provider.SourceApps, err: errors.New("lsappinfo hata")}
		collect := func(_ bool, _ string) ([]provider.Provider, *action.Executor, []provider.Group) {
			exec := action.New(f, false, action.Self{}, []provider.Provider{&provider.Apps{}})
			groups := []provider.Group{{Source: provider.SourceApps, Available: true, Items: []provider.Item{app}}}
			return []provider.Provider{st}, exec, groups
		}
		var out strings.Builder
		if err := runAction(provider.Stop, []string{"--yes", "--json", app.ID}, false, strings.NewReader(""), &out, collect); err != nil {
			t.Fatal(err)
		}
		var res actionResult
		if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
			t.Fatal(err)
		}
		if res.Status != "unverified" || !strings.Contains(res.Error, "lsappinfo hata") {
			t.Errorf("unverified bekleniyordu: %+v", res)
		}
	}
}
