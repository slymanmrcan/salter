package provider

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/runner"
)

func cmds(p Plan) string {
	var s []string
	for _, c := range p.Commands {
		s = append(s, c.String())
	}
	return strings.Join(s, " && ")
}

func wantPlan(t *testing.T, pl Planner, it Item, a Action, want string) {
	t.Helper()
	p, err := pl.Plan(it, a)
	if err != nil {
		t.Fatalf("%s %s: %v", a, it.ID, err)
	}
	if got := cmds(p); got != want {
		t.Errorf("%s %s:\n got %q\nwant %q", a, it.ID, got, want)
	}
}

func wantPlanErr(t *testing.T, pl Planner, it Item, a Action, sub string) {
	t.Helper()
	p, err := pl.Plan(it, a)
	if err == nil {
		t.Fatalf("%s %s: hata bekleniyordu, plan: %q", a, it.ID, cmds(p))
	}
	if !strings.Contains(err.Error(), sub) {
		t.Errorf("%s %s: hata %q, %q içermeli", a, it.ID, err, sub)
	}
}

// Planlayıcılar hiçbir komut çalıştırmamalı: runner yalnızca Executor'dan geçer.
func TestPlannersNeverRun(t *testing.T) {
	f := runner.NewFake()
	l := &Launchd{R: f, UID: 501, UserDir: t.TempDir()}
	planners := map[string]Planner{SourceBrew: &Brew{R: f}, SourceOrbStack: &OrbStack{R: f}, SourceLaunchd: l, SourceApps: &Apps{R: f}}
	for src, pl := range planners {
		for _, st := range []State{Running, Stopped, Loaded} {
			for _, a := range []Action{Start, Stop, Disable, Enable} {
				pl.Plan(Item{ID: src + ":x", Name: "x", Label: "x", Source: src, State: st}, a)
			}
		}
	}
	if len(f.Calls) != 0 {
		t.Errorf("planlayıcılar runner'ı çağırdı: %v", f.Calls)
	}
}

func TestBrewPlan(t *testing.T) {
	b := &Brew{}
	mail := Item{ID: "brew:mailpit", Name: "mailpit", Source: SourceBrew, State: Stopped}
	wantPlan(t, b, mail, Start, "brew services start mailpit")
	wantPlanErr(t, b, mail, Stop, "zaten durmuş")
	mail.State = Running
	wantPlan(t, b, mail, Stop, "brew services stop mailpit")
	wantPlanErr(t, b, mail, Start, "zaten çalışıyor")
	wantPlanErr(t, b, mail, Disable, "desteklenmiyor")

	pg := Item{ID: "brew:postgresql@16", Name: "postgresql@16", Source: SourceBrew, State: Running}
	wantPlan(t, b, pg, Stop, "brew services stop postgresql@16")

	ollama := Item{
		ID: "brew:ollama", Name: "ollama", Source: SourceBrew, State: Running,
		Path: "/Users/testuser/Library/LaunchAgents/homebrew.mxcl.ollama.plist",
	}
	p, err := b.Plan(ollama, Stop)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Warn, "Plist dosyası") || !strings.Contains(p.Warn, ollama.Path) {
		t.Errorf("LaunchAgents plist silinme uyarısı bekleniyordu: %q", p.Warn)
	}

	for _, bad := range []string{"--all", "a b", "x;rm", `x"y`, ""} {
		wantPlanErr(t, b, Item{Name: bad, State: Running}, Stop, "güvensiz")
	}
}

func TestOrbStackPlan(t *testing.T) {
	o := &OrbStack{}
	it := Item{ID: "orbstack", Name: "orbstack", Source: SourceOrbStack, State: Running}
	wantPlan(t, o, it, Stop, "orbctl stop")
	if p, _ := o.Plan(it, Stop); !strings.Contains(p.Warn, "container") {
		t.Errorf("stop uyarısı container'lardan bahsetmeli: %q", p.Warn)
	}
	it.State = Stopped
	wantPlan(t, o, it, Start, "orbctl start")
}

func TestLaunchdPlan(t *testing.T) {
	l, _ := newTestLaunchd(t)
	plist := filepath.Join(l.UserDir, "com.example.englishdaily.plist")
	ed := Item{ID: "launchd:com.example.englishdaily", Name: "com.example.englishdaily", Label: "com.example.englishdaily",
		Source: SourceLaunchd, State: Loaded, Path: plist}

	wantPlan(t, l, ed, Stop, "launchctl bootout gui/501/com.example.englishdaily")
	wantPlanErr(t, l, ed, Start, "zaten yüklü")
	wantPlan(t, l, ed, Disable, "launchctl disable gui/501/com.example.englishdaily")
	wantPlanErr(t, l, ed, Enable, "zaten enabled")

	ed.State = Stopped
	wantPlan(t, l, ed, Start, "launchctl bootstrap gui/501 "+plist)
	wantPlanErr(t, l, ed, Stop, "yüklü değil")

	ed.Disabled = true
	wantPlanErr(t, l, ed, Start, "önce enable")
	wantPlan(t, l, ed, Enable, "launchctl enable gui/501/com.example.englishdaily")
	ed.Disabled = false

	// Kullanıcı dizini dışındaki plist yüklenmez.
	other := filepath.Join(t.TempDir(), "com.example.englishdaily.plist")
	copyFile(t, plist, other)
	bad := ed
	bad.Path = other
	wantPlanErr(t, l, bad, Start, "içinde değil")
	bad.Path = filepath.Join(l.UserDir, "..", filepath.Base(l.UserDir), "..", "x.plist")
	wantPlanErr(t, l, bad, Start, "içinde değil")

	// Symlink ile dışarıya işaret eden plist reddedilir.
	link := filepath.Join(l.UserDir, "com.example.link.plist")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	bad = Item{Name: "com.example.link", Label: "com.example.link", State: Stopped, Path: link}
	wantPlanErr(t, l, bad, Start, "symlink")

	// Label'ı olmayan plist ve label uyuşmazlığı.
	ks := Item{Label: "com.google.keystone.agent", State: Stopped, Path: filepath.Join(l.UserDir, "com.google.keystone.agent.plist")}
	wantPlanErr(t, l, ks, Start, "Label yok")
	mis := ed
	mis.Label = "com.example.other"
	wantPlanErr(t, l, mis, Start, "uyuşmuyor")

	wantPlanErr(t, l, Item{Label: "-h", State: Loaded}, Stop, "güvensiz")
}

func TestAppsPlan(t *testing.T) {
	ap := &Apps{}
	it := Item{ID: "apps:com.example.Notes", Name: "Notes", Source: SourceApps, State: Running, Label: "com.example.Notes"}
	p, err := ap.Plan(it, Stop)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Commands[0]
	if c.Name != "osascript" || len(c.Args) != 2 || c.Args[0] != "-e" || c.Args[1] != `quit app id "com.example.Notes"` {
		t.Errorf("komut = %#v", c)
	}
	wantPlanErr(t, ap, it, Start, "zaten çalışıyor")
	it.State = Stopped
	wantPlan(t, ap, it, Start, "open -g -b com.example.Notes")
	// AppleScript enjeksiyonu: tırnak/boşluk içeren bundle id reddedilir.
	it.Label = `x" & do shell script "rm -rf ~`
	wantPlanErr(t, ap, it, Stop, "güvensiz")
}

func TestCheckMutable(t *testing.T) {
	cases := []struct {
		it   Item
		want error
	}{
		{Item{Protected: true}, ErrProtected},
		{Item{Label: "com.apple.Finder"}, ErrProtected}, // bayrak unutulsa bile
		{Item{Name: "com.apple.x"}, ErrProtected},
		{Item{NeedsSudo: true}, ErrNeedsSudo},
		{Item{Lock: "uygulama tarafından yüklenmiş"}, ErrLocked},
		{Item{Label: "com.example.ok"}, nil},
	}
	for _, c := range cases {
		if err := CheckMutable(c.it); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, beklenen %v", c.it, err, c.want)
		}
	}
}

func TestToggle(t *testing.T) {
	for st, want := range map[State]Action{Running: Stop, Loaded: Stop, Failed: Stop, Stopped: Start} {
		if a, err := Toggle(Item{State: st}); err != nil || a != want {
			t.Errorf("%s → %s, %v; beklenen %s", st, a, err, want)
		}
	}
	if _, err := Toggle(Item{State: Unknown}); err == nil {
		t.Error("unknown için hata bekleniyordu")
	}
	if PersistToggle(Item{Disabled: true}) != Enable || PersistToggle(Item{}) != Disable {
		t.Error("PersistToggle")
	}
}

func TestLaunchdListSetsDisabled(t *testing.T) {
	l, _ := newTestLaunchd(t)
	// print_gui.txt'te "disabled services" altında => disabled olan bir label.
	const lbl = "org.pqrs.karabiner.NotificationWindow"
	os.WriteFile(filepath.Join(l.UserDir, lbl+".plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>`+lbl+`</string></dict></plist>`), 0o644)
	items, err := l.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Label] = it
	}
	if !got[lbl].Disabled {
		t.Errorf("%s Disabled=true olmalı: %+v", lbl, got[lbl])
	}
	if got["com.example.englishdaily"].Disabled {
		t.Error("englishdaily enabled olmalı")
	}
}
