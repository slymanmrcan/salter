package netcheck

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/runner"
)

const lsofCmd = "lsof -nP -iTCP -sTCP:LISTEN -Fpcn"

func TestParseRealOutput(t *testing.T) {
	data, err := os.ReadFile("testdata/lsof_listen.txt")
	if err != nil {
		t.Fatal(err)
	}
	ls := Parse(data)
	var caddy []Listener
	for _, l := range ls {
		if l.Command == "caddy" {
			caddy = append(caddy, l)
		}
		if l.PID == 0 || l.Port == 0 || l.Host == "" {
			t.Errorf("eksik alan: %+v", l)
		}
	}
	// caddy: 127.0.0.1:2019, *:443, *:80
	if len(caddy) != 3 {
		t.Fatalf("caddy = %+v", caddy)
	}
	w := For(ls, caddy[0].PID).Warnings()
	if len(w) != 1 || !strings.Contains(w[0], "*:443") || !strings.Contains(w[0], "*:80") || strings.Contains(w[0], "2019") {
		t.Errorf("caddy uyarıları = %q", w)
	}
}

func TestParseDedupesIPv4IPv6AndToleratesJunk(t *testing.T) {
	out := "p700\ncControlCenter\nf10\nn*:7000\nf11\nn*:7000\nx??\nnbozuk\nn*:abc\n\np701\ncx\nn[::1]:8080\n"
	ls := Parse([]byte(out))
	if len(ls) != 2 || ls[0] != (Listener{PID: 700, Command: "ControlCenter", Host: "*", Port: 7000}) ||
		ls[1] != (Listener{PID: 701, Command: "x", Host: "[::1]", Port: 8080}) {
		t.Errorf("%+v", ls)
	}
	if len(Parse(nil)) != 0 {
		t.Error("boş girdi")
	}
}

// mailpit senaryosu (F3 gerçek testi): brew mailpit *:1025/*:8025 açtı,
// aynı portlar OrbStack'te 127.0.0.1'de zaten açıktı.
func TestMailpitScenario(t *testing.T) {
	out := "p900\ncOrbStack Helper\nn127.0.0.1:1025\nn127.0.0.1:8025\n" +
		"p950\ncmailpit\nn*:1025\nn*:8025\n"
	w := For(Parse([]byte(out)), 950).Warnings()
	want := []string{
		"tüm ağ arayüzlerinde dinliyor (*:1025, *:8025): yerel ağdan erişilebilir",
		"port 1025 başka süreçte de açık: OrbStack Helper (pid 900, 127.0.0.1)",
		"port 8025 başka süreçte de açık: OrbStack Helper (pid 900, 127.0.0.1)",
	}
	if strings.Join(w, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(w, "\n"), strings.Join(want, "\n"))
	}
}

func TestLocalOnlyNoWarnings(t *testing.T) {
	out := "p1\ncsvc\nn127.0.0.1:5000\nn[::1]:5000\n"
	if w := For(Parse([]byte(out)), 1).Warnings(); len(w) != 0 {
		t.Errorf("%q", w)
	}
}

func TestCheck(t *testing.T) {
	f := runner.NewFake()
	f.Set(lsofCmd, "p5\ncx\nn*:9\n", 0)
	w, err := Check(context.Background(), f, 5)
	if err != nil || len(w) != 1 {
		t.Errorf("w=%q err=%v", w, err)
	}
	// pid yoksa lsof hiç çalışmaz.
	f2 := runner.NewFake()
	if w, err := Check(context.Background(), f2, 0); w != nil || err != nil || len(f2.Calls) != 0 {
		t.Errorf("pid 0: %q %v %v", w, err, f2.Calls)
	}
	// Hiç dinleyici yok: lsof 1 ile çıkar, hata değil.
	f3 := runner.NewFake()
	f3.Set(lsofCmd, "", 1)
	if w, err := Check(context.Background(), f3, 5); len(w) != 0 || err != nil {
		t.Errorf("boş: %q %v", w, err)
	}
}
