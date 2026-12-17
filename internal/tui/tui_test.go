package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/slymanmrcan/salter/internal/provider"
)

type stub struct {
	name  string
	items []provider.Item
	err   error
	calls int
}

func (s *stub) Name() string                   { return s.name }
func (s *stub) Available(context.Context) bool { return true }
func (s *stub) List(context.Context) ([]provider.Item, error) {
	s.calls++
	return s.items, s.err
}

func item(src, name string, st provider.State) provider.Item {
	return provider.Item{ID: src + ":" + name, Name: name, Source: src, State: st, Label: name}
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

// run bir komutu çalıştırıp (Batch'leri açarak) üretilen mesajları modele verir.
// Tick'ler beklenmez, yok sayılır.
func run(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = run(t, m, c)
		}
		return m
	case fastMsg, slowMsg:
		nm, _ := m.Update(msg) // dönen Tick yok sayılır
		return nm.(Model)
	case actionMsg, profileMsg:
		nm, cmd := m.Update(msg) // ardından yenileme gelir
		return run(t, nm.(Model), cmd)
	}
	return m
}

func press(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		nm, cmd := m.Update(key(k))
		m = run(t, nm.(Model), cmd)
	}
	return m
}

func newTestModel(t *testing.T) (Model, *stub, *stub) {
	t.Helper()
	brew := &stub{name: "brew", items: []provider.Item{
		item("brew", "caddy", provider.Running),
		item("brew", "mailpit", provider.Stopped),
	}}
	ld := &stub{name: "launchd", items: []provider.Item{
		item("launchd", "com.example.daily", provider.Loaded),
		{ID: "launchd:com.apple.Finder", Name: "com.apple.Finder", Source: "launchd", State: provider.Running, Protected: true},
	}}
	m := New(Options{Fast: []provider.Provider{brew, ld}, Refresh: 3 * time.Second, SlowRefresh: time.Minute})
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = run(t, nm.(Model), m.Init())
	return m, brew, ld
}

func plain(m Model) string { return ansi.Strip(m.render()) }

func TestInitialListHidesProtected(t *testing.T) {
	m, _, _ := newTestModel(t)
	out := plain(m)
	for _, want := range []string{"── brew (2)", "caddy", "mailpit", "com.example.daily", "+1 korumalı gizli"} {
		if !strings.Contains(out, want) {
			t.Errorf("çıktıda %q yok:\n%s", want, out)
		}
	}
	if strings.Contains(out, "com.apple.Finder") {
		t.Error("korumalı öğe varsayılan olarak gizli olmalı")
	}
	m = press(t, m, "a")
	if !strings.Contains(plain(m), "com.apple.Finder") {
		t.Error("a ile korumalılar görünmeli")
	}
}

func TestCursorSkipsHeadersAndIsBounded(t *testing.T) {
	m, _, _ := newTestModel(t)
	if m.selected().Name != "caddy" {
		t.Fatalf("ilk seçili = %s", m.selected().Name)
	}
	m = press(t, m, "j", "down")
	if m.selected().Name != "com.example.daily" {
		t.Errorf("iki aşağı = %s (grup başlığı atlanmalı)", m.selected().Name)
	}
	m = press(t, m, "j", "j", "j")
	if m.selected().Name != "com.example.daily" {
		t.Errorf("sonda kalmalı: %s", m.selected().Name)
	}
	m = press(t, m, "g")
	if m.selected().Name != "caddy" {
		t.Errorf("g başa dönmeli: %s", m.selected().Name)
	}
	m = press(t, m, "k")
	if m.selected().Name != "caddy" {
		t.Errorf("başta kalmalı: %s", m.selected().Name)
	}
}

func TestFilter(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = press(t, m, "/", "m", "a", "i", "l")
	out := plain(m)
	if !strings.Contains(out, "── brew (1)") || !strings.Contains(out, "mailpit") || strings.Contains(out, "caddy") || strings.Contains(out, "launchd") {
		t.Errorf("filtre 'mail' yalnızca mailpit'i göstermeli:\n%s", out)
	}
	if m.selected().Name != "mailpit" {
		t.Errorf("seçili = %v", m.selected())
	}
	m = press(t, m, "enter", "j") // filtre modundan çık, gezinme çalışsın
	if !strings.Contains(plain(m), "filtre: mail") {
		t.Error("uygulanmış filtre altta görünmeli")
	}
	m = press(t, m, "esc")
	if !strings.Contains(plain(m), "caddy") {
		t.Error("esc filtreyi temizlemeli")
	}
}

func TestSelectionSurvivesRefresh(t *testing.T) {
	m, brew, _ := newTestModel(t)
	m = press(t, m, "j") // mailpit
	brew.items = []provider.Item{item("brew", "aaa-yeni", provider.Stopped), brew.items[1], brew.items[0]}
	m = press(t, m, "r")
	if brew.calls != 2 {
		t.Fatalf("r yeniden toplamalı, calls=%d", brew.calls)
	}
	if m.selected().Name != "mailpit" {
		t.Errorf("yenileme sonrası seçim korunmalı: %s", m.selected().Name)
	}
}

func TestProviderErrorShownWithoutCrash(t *testing.T) {
	bad := &stub{name: "orbstack", err: errors.New("orbctl patladı")}
	good := &stub{name: "brew", items: []provider.Item{item("brew", "caddy", provider.Running)}}
	m := New(Options{Fast: []provider.Provider{bad, good}, Refresh: time.Second, SlowRefresh: time.Minute})
	m = run(t, m, m.Init())
	out := plain(m)
	if !strings.Contains(out, "HATA: orbctl patladı") || !strings.Contains(out, "caddy") {
		t.Errorf("hata grubu ve diğerleri görünmeli:\n%s", out)
	}
}

func TestSlowGroupAnnotatesOnce(t *testing.T) {
	brew := &stub{name: "brew", items: []provider.Item{item("brew", "ollama", provider.Stopped)}}
	btm := &annotStub{stub: stub{name: provider.SourceBTM}}
	m := New(Options{Fast: []provider.Provider{brew}, Slow: btm, Refresh: time.Second, SlowRefresh: time.Minute})
	if !strings.Contains(plain(m), "giriş öğeleri okunuyor") {
		t.Error("yavaş okuma göstergesi olmalı")
	}
	m = run(t, m, m.Init())
	m = press(t, m, "r", "r")
	out := plain(m)
	if n := strings.Count(out, "izin kapalı"); n != 1 {
		t.Errorf("not tam bir kez görünmeli, %d kez:\n%s", n, out)
	}
}

type annotStub struct{ stub }

func (a *annotStub) Annotations() map[string]string {
	return map[string]string{"ollama": "izin kapalı"}
}

func TestHelpAndQuit(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = press(t, m, "space")
	if !strings.Contains(plain(m), "aç/kapa bu oturumda kapalı") {
		t.Error("Exec yokken space kapalı olduğunu bildirmeli")
	}
	m = press(t, m, "?")
	if !strings.Contains(plain(m), "tuşlar") {
		t.Error("? yardımı açmalı")
	}
	m = press(t, m, "x")
	if strings.Contains(plain(m), "Bir tuşa basınca") {
		t.Error("tuş yardımı kapatmalı")
	}
	_, cmd := m.Update(key("q"))
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q çıkmalı")
	}
}

func TestTinyWindowDoesNotPanic(t *testing.T) {
	m, _, _ := newTestModel(t)
	for _, sz := range [][2]int{{0, 0}, {5, 3}, {20, 4}} {
		nm, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		_ = nm.(Model).render()
	}
}

func TestScrollKeepsCursorVisible(t *testing.T) {
	var items []provider.Item
	for i := range 40 {
		items = append(items, item("brew", "svc"+string(rune('A'+i%26))+string(rune('a'+i/26)), provider.Stopped))
	}
	m := New(Options{Fast: []provider.Provider{&stub{name: "brew", items: items}}, Refresh: time.Second, SlowRefresh: time.Minute})
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m = run(t, nm.(Model), m.Init())
	m = press(t, m, "G")
	if !strings.Contains(plain(m), m.selected().Name) {
		t.Errorf("son öğe görünür olmalı: %s", m.selected().Name)
	}
	if lines := strings.Count(plain(m), "\n") + 1; lines > 12 {
		t.Errorf("ekran yüksekliğini aşmamalı: %d satır", lines)
	}
}
