// Package netcheck bir sürecin dinlediği TCP portlarını salt okunur olarak
// inceler (lsof). Amaç başlatılan bir servis hakkında uyarı vermektir:
// tüm ağ arayüzlerinde mi dinliyor (yerel ağdan erişilebilir), aynı portu
// başka bir süreç de dinliyor mu. Hiçbir şeyi değiştirmez.
package netcheck

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/slymanmrcan/salter/internal/runner"
)

// Listener dinlenen tek bir TCP adresidir.
type Listener struct {
	PID     int
	Command string
	Host    string // "*", "127.0.0.1", "[::1]" …
	Port    int
}

// Public adres tüm arayüzleri (dolayısıyla yerel ağı) kapsıyor mu?
func (l Listener) Public() bool {
	switch l.Host {
	case "*", "0.0.0.0", "[::]", "::":
		return true
	}
	return false
}

// Listeners sistemdeki (kullanıcının görebildiği) tüm TCP dinleyicilerini okur.
func Listeners(ctx context.Context, r runner.Runner) ([]Listener, error) {
	res, err := r.Run(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcn")
	if err != nil {
		return nil, err
	}
	// lsof hiç eşleşme yoksa 1 ile çıkar; çıktı boşsa bu hata değildir.
	if res.ExitCode != 0 && len(bytes.TrimSpace(res.Stdout)) > 0 {
		return nil, fmt.Errorf("lsof: çıkış %d", res.ExitCode)
	}
	return Parse(res.Stdout), nil
}

// Parse `lsof -F pcn` çıktısını okur. Tanınmayan satırları atlar; aynı
// süreçte aynı adres (IPv4/IPv6 ayrı fd) bir kez döner.
func Parse(out []byte) []Listener {
	var ls []Listener
	seen := map[Listener]bool{}
	var pid int
	var cmd string
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		v := line[1:]
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(v)
			cmd = ""
		case 'c':
			cmd = v
		case 'n':
			i := strings.LastIndexByte(v, ':')
			if i <= 0 || pid == 0 {
				continue
			}
			port, err := strconv.Atoi(v[i+1:])
			if err != nil {
				continue
			}
			l := Listener{PID: pid, Command: cmd, Host: v[:i], Port: port}
			if !seen[l] {
				seen[l] = true
				ls = append(ls, l)
			}
		}
	}
	return ls
}

// Report pid'in dinlediği portlar ve aynı portu dinleyen diğer süreçlerdir.
type Report struct {
	Own       []Listener
	Conflicts []Listener // başka pid, aynı port
}

// For pid için raporu çıkarır.
func For(all []Listener, pid int) Report {
	var r Report
	ports := map[int]bool{}
	for _, l := range all {
		if l.PID == pid {
			r.Own = append(r.Own, l)
			ports[l.Port] = true
		}
	}
	for _, l := range all {
		if l.PID != pid && ports[l.Port] {
			r.Conflicts = append(r.Conflicts, l)
		}
	}
	return r
}

// Warnings kullanıcıya gösterilecek uyarılardır; sorun yoksa boş.
func (r Report) Warnings() []string {
	var out []string
	var public []string
	for _, l := range r.Own {
		if l.Public() {
			public = append(public, fmt.Sprintf("%s:%d", l.Host, l.Port))
		}
	}
	if len(public) > 0 {
		public = slices.Compact(public)
		out = append(out, "tüm ağ arayüzlerinde dinliyor ("+strings.Join(public, ", ")+"): yerel ağdan erişilebilir")
	}
	byPort := map[int][]string{}
	var ports []int
	for _, l := range r.Conflicts {
		if _, ok := byPort[l.Port]; !ok {
			ports = append(ports, l.Port)
		}
		who := fmt.Sprintf("%s (pid %d, %s)", l.Command, l.PID, l.Host)
		if !slices.Contains(byPort[l.Port], who) {
			byPort[l.Port] = append(byPort[l.Port], who)
		}
	}
	slices.Sort(ports)
	for _, p := range ports {
		out = append(out, fmt.Sprintf("port %d başka süreçte de açık: %s", p, strings.Join(byPort[p], ", ")))
	}
	return out
}

// Check pid için uyarıları üretir. lsof çalışmazsa uyarı yerine hata döner;
// çağıran bunu yalnızca bilgi olarak göstermeli.
func Check(ctx context.Context, r runner.Runner, pid int) ([]string, error) {
	if pid <= 0 {
		return nil, nil
	}
	all, err := Listeners(ctx, r)
	if err != nil {
		return nil, err
	}
	return For(all, pid).Warnings(), nil
}
