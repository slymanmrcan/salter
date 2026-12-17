package provider

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slymanmrcan/salter/internal/runner"
)

// BTM Sistem Ayarları > Genel > Giriş Öğeleri'nin (Background Task Management)
// kaydını `sfltool dumpbtm` ile okur. Salt okunurdur: root'suz değiştirmenin
// desteklenen yolu yok. sudo asla istenmez; komut başarısızsa grup hata gösterir.
type BTM struct {
	R   runner.Runner
	UID int

	mu         sync.Mutex
	disallowed map[string]bool // launchd label → arka plan izni kapalı
}

func NewBTM(r runner.Runner) *BTM { return &BTM{R: r, UID: os.Getuid()} }

func (b *BTM) Name() string { return SourceBTM }

func (b *BTM) Available(context.Context) bool {
	_, err := b.R.LookPath("sfltool")
	return err == nil
}

const btmLock = "Sistem Ayarları > Giriş Öğeleri"

// sfltool dumpbtm bu Mac'te 12-26 sn sürüyor; ayrı ve geniş bir zaman aşımı.
const btmTimeout = 60 * time.Second

// gösterilecek tipler; legacy agent/daemon launchd grubunda zaten var.
var btmShownTypes = map[string]bool{"app": true, "login item": true, "agent": true}

func (b *BTM) List(ctx context.Context) ([]Item, error) {
	ctx, cancel := context.WithTimeout(ctx, btmTimeout)
	defer cancel()
	res, err := b.R.Run(ctx, "sfltool", "dumpbtm")
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("sfltool dumpbtm: çıkış %d (root gerektirebilir; sudo otomatik çalıştırılmaz): %s",
			res.ExitCode, firstLine(res.Stderr))
	}
	recs, err := parseDumpBTM(res.Stdout)
	if err != nil {
		return nil, err
	}

	disallowed := map[string]bool{}
	var items []Item
	for _, r := range recs {
		if r.UID != b.UID {
			continue
		}
		on := r.Enabled && r.Allowed
		if strings.HasPrefix(r.Type, "legacy ") {
			if !r.Allowed && r.Label() != "" {
				disallowed[r.Label()] = true
			}
			continue
		}
		if !btmShownTypes[r.Type] {
			continue
		}
		it := Item{
			Name:   r.Name,
			Source: SourceBTM,
			Label:  r.Label(),
			Path:   r.URL,
			State:  Disabled,
			Lock:   btmLock,
			Note:   r.Type,
		}
		if on {
			it.State = Enabled
		}
		if it.Name == "" {
			it.Name = it.Label
		}
		it.ID = SourceBTM + ":" + r.Identifier
		it.Protected = isAppleID(it.Label)
		items = append(items, it)
	}
	b.mu.Lock()
	b.disallowed = disallowed
	b.mu.Unlock()
	return items, nil
}

// Annotations Collect tarafından diğer gruplara not düşmek için kullanılır.
func (b *BTM) Annotations() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]string{}
	for l := range b.disallowed {
		out[l] = "Giriş Öğeleri'nde arka plan izni kapalı"
	}
	return out
}

// --- sfltool dumpbtm ---

type btmRecord struct {
	UID         int
	Name        string
	Type        string // "app", "legacy agent", ...
	Enabled     bool
	Allowed     bool
	Identifier  string // "8.sh.brew.ollama", "2.com.foo.app"
	BundleID    string
	URL         string
	Disposition string
}

var reIDPrefix = regexp.MustCompile(`^\d+\.`)

// Label tip önekini atılmış kimliği (launchd label / bundle id) verir.
func (r btmRecord) Label() string {
	if r.BundleID != "" {
		return r.BundleID
	}
	return reIDPrefix.ReplaceAllString(r.Identifier, "")
}

var (
	reBTMUID   = regexp.MustCompile(`Records for UID (-?\d+)`)
	reBTMItem  = regexp.MustCompile(`^\s*#\d+:\s*$`)
	reBTMField = regexp.MustCompile(`^\s*([A-Z][A-Za-z ]*?):\s?(.*)$`)
	reBTMType  = regexp.MustCompile(`^(.*?)\s*\(0x[0-9a-fA-F]+\)\s*$`)
)

// parseDumpBTM blok formatını okur. Bilinmeyen alanları yok sayar; iç içe
// "Embedded Item Identifiers" listesi (#1: değer) öğe başlığı sayılmaz.
func parseDumpBTM(data []byte) ([]btmRecord, error) {
	var recs []btmRecord
	var cur *btmRecord
	uid, sawUID := 0, false
	flush := func() {
		if cur != nil && (cur.Identifier != "" || cur.Name != "") {
			recs = append(recs, *cur)
		}
		cur = nil
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := reBTMUID.FindStringSubmatch(line); m != nil {
			flush()
			uid, _ = strconv.Atoi(m[1])
			sawUID = true
			continue
		}
		if reBTMItem.MatchString(line) {
			flush()
			cur = &btmRecord{UID: uid}
			continue
		}
		if cur == nil {
			continue
		}
		m := reBTMField.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		val := strings.TrimSpace(m[2])
		if val == "(null)" {
			val = ""
		}
		switch m[1] {
		case "Name":
			cur.Name = val
		case "Type":
			if t := reBTMType.FindStringSubmatch(val); t != nil {
				val = t[1]
			}
			cur.Type = val
		case "Disposition":
			cur.Disposition = val
			cur.Enabled, cur.Allowed = parseDisposition(val)
		case "Identifier":
			cur.Identifier = val
		case "Bundle Identifier":
			cur.BundleID = val
		case "URL":
			cur.URL = val
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("sfltool çıktısı okunamadı: %w", err)
	}
	if !sawUID {
		return nil, fmt.Errorf("sfltool çıktısında 'Records for UID' bulunamadı (format değişmiş olabilir)")
	}
	return recs, nil
}

// parseDisposition "[enabled, allowed, notified] (0xb)" → enabled, allowed.
func parseDisposition(s string) (enabled, allowed bool) {
	start, end := strings.IndexByte(s, '['), strings.IndexByte(s, ']')
	if start < 0 || end < start {
		return false, false
	}
	for _, f := range strings.Split(s[start+1:end], ",") {
		switch strings.TrimSpace(f) {
		case "enabled":
			enabled = true
		case "allowed":
			allowed = true
		}
	}
	return
}
