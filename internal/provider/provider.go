// Package provider, arka planda çalışan şeyleri farklı kaynaklardan
// (launchd, brew, OrbStack, login items, uygulamalar) ortak bir Item listesine çevirir.
package provider

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/slymanmrcan/salter/internal/runner"
)

type State string

const (
	Running  State = "running"
	Stopped  State = "stopped"
	Loaded   State = "loaded" // launchd'ye yüklü ama süreç yok (ör. zamanlanmış iş)
	Enabled  State = "enabled"
	Disabled State = "disabled"
	Failed   State = "error"
	Unknown  State = "unknown"
)

type Item struct {
	ID     string `json:"id"` // kaynak:ad, ör. "brew:caddy"
	Name   string `json:"name"`
	Source string `json:"source"`
	State  State  `json:"state"`
	PID    int    `json:"pid,omitempty"`

	CPU      float64 `json:"cpu,omitempty"`       // yüzde, tek çekirdek = 100
	MemBytes uint64  `json:"mem_bytes,omitempty"` // RSS

	// Protected: com.apple.* / SIP; asla dokunulmaz.
	Protected bool `json:"protected,omitempty"`
	// Lock boş değilse öğe salt okunurdur ve nedenini söyler.
	Lock      string `json:"lock,omitempty"`
	NeedsSudo bool   `json:"needs_sudo,omitempty"`
	// Disabled launchd'nin kalıcı "disabled services" listesinde mi.
	Disabled bool `json:"disabled,omitempty"`
	// Note ek bilgi: "kalıcı olarak disabled", "son çıkış 127" vb.
	Note string `json:"note,omitempty"`

	// Kaynağa özel veriler (komut üretmek için).
	Label string `json:"label,omitempty"` // launchd label / bundle id
	Path  string `json:"path,omitempty"`  // plist veya .app yolu
}

// Locked öğenin değiştirilemez olup olmadığını söyler.
func (it Item) Locked() bool { return it.Protected || it.Lock != "" || it.NeedsSudo }

type Provider interface {
	Name() string
	// Available false ise provider sessizce atlanır (ör. orbctl kurulu değil).
	Available(ctx context.Context) bool
	List(ctx context.Context) ([]Item, error)
}

// Group bir provider'ın sonucudur; Err doluysa diğer gruplar etkilenmez.
type Group struct {
	Source    string `json:"source"`
	Available bool   `json:"available"`
	Items     []Item `json:"items"`
	Err       string `json:"error,omitempty"`
}

// Collect tüm provider'ları paralel çalıştırır. Bir provider hata verir ya da
// panikler ise yalnızca onun grubu hata durumuna düşer.
func Collect(ctx context.Context, ps []Provider) []Group {
	groups := make([]Group, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			groups[i] = collectOne(ctx, p)
		}()
	}
	wg.Wait()
	ApplyAnnotations(ps, groups)
	return groups
}

func collectOne(ctx context.Context, p Provider) (g Group) {
	g.Source = p.Name()
	defer func() {
		if r := recover(); r != nil {
			g.Items = nil
			g.Err = fmt.Sprintf("panic: %v", r)
		}
	}()
	if !p.Available(ctx) {
		return g
	}
	g.Available = true
	items, err := p.List(ctx)
	if err != nil {
		g.Err = err.Error()
	}
	g.Items = items
	return g
}

// isAppleID com.apple.* ile başlayan label/bundle id'leri yakalar.
func isAppleID(id string) bool {
	return strings.HasPrefix(id, "com.apple.")
}

// annotator, başka gruplardaki öğelere label üzerinden not düşebilen
// provider'dır (ör. BTM: "arka plan izni kapalı").
type annotator interface {
	Annotations() map[string]string
}

// ApplyAnnotations ps içindeki annotator'ların notlarını gruplara işler.
// TUI'de BTM ayrı (seyrek) toplandığı için dışarıdan da çağrılır.
func ApplyAnnotations(ps []Provider, groups []Group) {
	for _, p := range ps {
		a, ok := p.(annotator)
		if !ok {
			continue
		}
		notes := a.Annotations()
		for gi := range groups {
			for ii := range groups[gi].Items {
				it := &groups[gi].Items[ii]
				if n, ok := notes[it.Label]; ok && it.Source != p.Name() {
					it.Note = joinNote(it.Note, n)
				}
			}
		}
	}
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	if strings.Contains(a, b) {
		return a
	}
	return a + "; " + b
}

// Default bu Mac'te kullanılan provider'ları gösterim sırasıyla döner.
func Default(r runner.Runner) []Provider {
	return []Provider{
		&OrbStack{R: r},
		&Brew{R: r},
		NewLaunchd(r),
		&Apps{R: r},
		NewBTM(r),
	}
}
