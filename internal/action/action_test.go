package action

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
)

var allActions = []provider.Action{provider.Start, provider.Stop, provider.Disable, provider.Enable}

func td(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "provider", "testdata", "macos27", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// newExec gerçek provider'larla (planlayıcılar) ve aksiyonlar için ayrı bir
// Fake runner ile Executor kurar. act'e düşen her çağrı runner'a ulaşmış demektir.
func newExec(t *testing.T, self Self) (*Executor, *runner.Fake) {
	t.Helper()
	act := runner.NewFake()
	list := runner.NewFake()
	ps := []provider.Provider{
		&provider.Brew{R: list}, &provider.OrbStack{R: list},
		&provider.Launchd{R: list, UID: 501, UserDir: t.TempDir()}, &provider.Apps{R: list},
		provider.NewBTM(list),
	}
	return New(act, false, self, ps), act
}

func emptySelf() Self {
	return Self{PIDs: map[int]bool{}, AppPaths: map[string]bool{}, BundleIDs: map[string]bool{}}
}

// Kilitli/korumalı hiçbir öğe, hiçbir aksiyonda runner'a ulaşmamalı.
func TestLockedItemsNeverReachRunner(t *testing.T) {
	self := emptySelf()
	self.PIDs[4242] = true
	self.AppPaths["/Applications/Ghostty.app"] = true
	self.BundleIDs["com.mitchellh.ghostty"] = true
	e, act := newExec(t, self)

	locked := map[string]provider.Item{
		"protected":       {ID: "launchd:com.apple.Finder", Name: "com.apple.Finder", Label: "com.apple.Finder", Source: "launchd", State: provider.Running, Protected: true},
		"apple-unflagged": {ID: "launchd:com.apple.x", Name: "com.apple.x", Label: "com.apple.x", Source: "launchd", State: provider.Running},
		"apple-app":       {ID: "apps:com.apple.Safari", Name: "Safari", Label: "com.apple.Safari", Source: "apps", State: provider.Running},
		"needs-sudo":      {ID: "brew:pg", Name: "pg", Source: "brew", State: provider.Running, NeedsSudo: true},
		"library-agent":   {ID: "launchd:com.vendor.agent", Name: "com.vendor.agent", Label: "com.vendor.agent", Source: "launchd", State: provider.Running, Lock: "/Library/LaunchAgents salt okunur"},
		"app-loaded":      {ID: "launchd:com.vendor.helper", Name: "com.vendor.helper", Label: "com.vendor.helper", Source: "launchd", State: provider.Loaded, Lock: "uygulama tarafından yüklenmiş"},
		"claude":          {ID: "apps:com.anthropic.claudefordesktop", Name: "Claude", Label: "com.anthropic.claudefordesktop", Source: "apps", State: provider.Running, Path: "/Applications/Claude.app"},
		"claude-launchd":  {ID: "launchd:com.anthropic.x", Name: "com.anthropic.x", Label: "com.anthropic.x", Source: "launchd", State: provider.Running},
		"self-pid":        {ID: "brew:x", Name: "x", Source: "brew", State: provider.Running, PID: 4242},
		"self-terminal":   {ID: "apps:com.mitchellh.ghostty", Name: "Ghostty", Label: "com.mitchellh.ghostty", Source: "apps", State: provider.Running, Path: "/Applications/Ghostty.app"},
		"self-app-path":   {ID: "apps:x.term", Name: "Term", Label: "x.term", Source: "apps", State: provider.Running, Path: "/Applications/Ghostty.app"},
		"self-bundle-id":  {ID: "apps:com.mitchellh.ghostty", Name: "Ghostty", Label: "com.mitchellh.ghostty", Source: "apps", State: provider.Running, Path: "/elsewhere/Ghostty.app"},
		"login-items":     {ID: "btm:8.x", Name: "x", Label: "x", Source: provider.SourceBTM, State: provider.Enabled},
		"unknown-source":  {ID: "zz:x", Name: "x", Label: "x", Source: "zz", State: provider.Running},
	}
	for name, it := range locked {
		for _, a := range allActions {
			if _, err := e.Plan(it, a); err == nil {
				t.Errorf("%s/%s: Plan hata vermeliydi", name, a)
			}
			if _, err := e.Do(context.Background(), it, a); err == nil {
				t.Errorf("%s/%s: Do hata vermeliydi", name, a)
			}
		}
	}
	if len(act.Calls) != 0 {
		t.Fatalf("kilitli öğeler runner'a ulaştı: %v", act.Calls)
	}
}

// Gerçek listeleme çıktısından gelen tüm kilitli öğeler için aynı garanti.
func TestLockedItemsFromRealListings(t *testing.T) {
	list := runner.NewFake()
	list.Set("launchctl print gui/501", td(t, "print_gui.txt"), 0)
	list.Set("lsappinfo list", td(t, "lsappinfo_list.txt"), 0)
	sys := t.TempDir()
	os.WriteFile(filepath.Join(sys, "com.vendor.agent.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>com.vendor.agent</string></dict></plist>`), 0o644)
	ps := []provider.Provider{
		&provider.Launchd{R: list, UID: 501, UserDir: t.TempDir(), SystemDir: sys},
		&provider.Apps{R: list},
	}
	groups := provider.Collect(context.Background(), ps)
	self := emptySelf()
	self.Mark(groups)

	act := runner.NewFake()
	e := New(act, false, self, ps)
	var locked, claude int
	for _, g := range groups {
		if g.Err != "" {
			t.Fatalf("%s: %s", g.Source, g.Err)
		}
		for _, it := range g.Items {
			if it.Label == "com.anthropic.claudefordesktop" {
				claude++
				if !it.Locked() {
					t.Errorf("Claude kilitli işaretlenmeli: %+v", it)
				}
			}
			if !it.Locked() {
				continue
			}
			locked++
			for _, a := range allActions {
				if _, err := e.Do(context.Background(), it, a); err == nil {
					t.Errorf("%s/%s: hata bekleniyordu", it.ID, a)
				}
			}
		}
	}
	if locked < 100 || claude != 1 {
		t.Errorf("kilitli=%d claude=%d; test verisi beklenenden az", locked, claude)
	}
	if len(act.Calls) != 0 {
		t.Fatalf("kilitli öğeler runner'a ulaştı: %v", act.Calls)
	}
}

func TestDoRunsPlannedCommands(t *testing.T) {
	e, act := newExec(t, emptySelf())
	act.Set("brew services start mailpit", "", 0)
	it := provider.Item{ID: "brew:mailpit", Name: "mailpit", Source: "brew", State: provider.Stopped}
	out, err := e.Do(context.Background(), it, provider.Start)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(act.Calls, "|") != "brew services start mailpit" || len(out.Ran) != 1 {
		t.Errorf("calls=%v ran=%v", act.Calls, out.Ran)
	}
	if !strings.Contains(out.Summary(), "mailpit") {
		t.Errorf("özet: %q", out.Summary())
	}
}

func TestDoReportsFailure(t *testing.T) {
	e, act := newExec(t, emptySelf())
	act.Results["orbctl stop"] = runner.Result{ExitCode: 1, Stderr: []byte("permission denied\nmore")}
	_, err := e.Do(context.Background(), provider.Item{ID: "orbstack", Name: "orbstack", Source: "orbstack", State: provider.Running}, provider.Stop)
	if err == nil || !strings.Contains(err.Error(), "çıkış 1: permission denied") {
		t.Errorf("err = %v", err)
	}
	act.Errors["orbctl start"] = errors.New("zaman aşımı")
	_, err = e.Do(context.Background(), provider.Item{ID: "orbstack", Name: "orbstack", Source: "orbstack", State: provider.Stopped}, provider.Start)
	if err == nil || !strings.Contains(err.Error(), "zaman aşımı") {
		t.Errorf("err = %v", err)
	}
}

func TestDryRunNeverExecutes(t *testing.T) {
	var log bytes.Buffer
	dry := &runner.DryRun{W: &log}
	list := runner.NewFake()
	e := New(dry, true, emptySelf(), []provider.Provider{&provider.Brew{R: list}})
	it := provider.Item{ID: "brew:caddy", Name: "caddy", Source: "brew", State: provider.Running}
	out, err := e.Do(context.Background(), it, provider.Stop)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(dry.Calls, "|") != "brew services stop caddy" {
		t.Errorf("dry calls = %v", dry.Calls)
	}
	if !strings.HasPrefix(out.Summary(), "[dry-run]") || !strings.Contains(log.String(), "[dry-run] brew services stop caddy") {
		t.Errorf("özet=%q log=%q", out.Summary(), log.String())
	}
	if len(list.Calls) != 0 {
		t.Errorf("dry-run listeleme runner'ını kullandı: %v", list.Calls)
	}
	// Kilitli öğe dry-run'da da reddedilir.
	if _, err := e.Do(context.Background(), provider.Item{Source: "brew", Name: "x", Protected: true, State: provider.Running}, provider.Stop); err == nil {
		t.Error("dry-run'da da korumalı öğe reddedilmeli")
	}
	if len(dry.Calls) != 1 {
		t.Errorf("dry calls = %v", dry.Calls)
	}
}

func TestSudoHintShowsCommandWithoutRunning(t *testing.T) {
	e, act := newExec(t, emptySelf())
	it := provider.Item{ID: "brew:pg", Name: "pg", Source: "brew", State: provider.Running, NeedsSudo: true}
	_, err := e.Plan(it, provider.Stop)
	if !errors.Is(err, provider.ErrNeedsSudo) || !strings.Contains(err.Error(), "sudo brew services stop pg") {
		t.Errorf("err = %v", err)
	}
	if len(act.Calls) != 0 {
		t.Errorf("calls = %v", act.Calls)
	}
}

func TestAppBundle(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Ghostty.app/Contents/MacOS/ghostty":                          "/Applications/Ghostty.app",
		"/Applications/Claude.app/Contents/Frameworks/Claude Helper.app/Contents/x": "/Applications/Claude.app",
		"/bin/zsh": "",
	} {
		if got := appBundle(exe); got != want {
			t.Errorf("%s → %q, beklenen %q", exe, got, want)
		}
	}
}

func TestDetectSelfIncludesOwnProcess(t *testing.T) {
	s := DetectSelf()
	if !s.PIDs[os.Getpid()] || !s.PIDs[os.Getppid()] {
		t.Errorf("kendi süreci ve üst süreci olmalı: %v", s.PIDs)
	}
	if s.PIDs[1] {
		t.Error("launchd (pid 1) dahil edilmemeli")
	}
}

func TestMarkKeepsExistingLock(t *testing.T) {
	g := []provider.Group{{Items: []provider.Item{
		{Label: "com.anthropic.claudefordesktop", Source: "apps"},
		{Label: "com.anthropic.x", Source: "launchd", Lock: "önceki"},
		{Label: "com.example.ok", Source: "apps"},
	}}}
	emptySelf().Mark(g)
	if !strings.Contains(g[0].Items[0].Lock, "Claude") || g[0].Items[1].Lock != "önceki" || g[0].Items[2].Lock != "" {
		t.Errorf("%+v", g[0].Items)
	}
}

func TestAddEnvLocksTerminalFromTermProgramAndLCTerminal(t *testing.T) {
	s := emptySelf()
	env := map[string]string{
		"TERM_PROGRAM": "ghostty",
		"LC_TERMINAL":  "iTerm2",
	}
	s.addEnv(func(k string) string { return env[k] })

	for _, id := range []string{"com.mitchellh.ghostty", "com.googlecode.iterm2"} {
		it := provider.Item{ID: "apps:" + id, Source: provider.SourceApps, Label: id, State: provider.Running}
		if r := s.Reason(it); !strings.Contains(r, "terminal") {
			t.Errorf("%s kilitlenmeliydi, Reason=%q", id, r)
		}
	}
	other := provider.Item{ID: "apps:com.example.Notes", Source: provider.SourceApps, Label: "com.example.Notes", State: provider.Running}
	if r := s.Reason(other); r != "" {
		t.Errorf("ilgisiz uygulama kilitlenmemeli: %q", r)
	}
}
