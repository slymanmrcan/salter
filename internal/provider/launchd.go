package provider

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/slymanmrcan/salter/internal/runner"
	"howett.net/plist"
)

const (
	SourceLaunchd  = "launchd"
	SourceBrew     = "brew"
	SourceOrbStack = "orbstack"
	SourceBTM      = "login-items"
	SourceApps     = "apps"
)

// Launchd kullanıcının gui/<uid> domain'indeki ajanları listeler.
// Yalnızca UserDir'deki plist'ler değiştirilebilir; geri kalanı kilitlidir.
type Launchd struct {
	R         runner.Runner
	UID       int
	UserDir   string // ~/Library/LaunchAgents
	SystemDir string // /Library/LaunchAgents (salt okunur)
}

func NewLaunchd(r runner.Runner) *Launchd {
	home, _ := os.UserHomeDir()
	return &Launchd{
		R:         r,
		UID:       os.Getuid(),
		UserDir:   filepath.Join(home, "Library", "LaunchAgents"),
		SystemDir: "/Library/LaunchAgents",
	}
}

func (l *Launchd) Name() string { return SourceLaunchd }

func (l *Launchd) Available(context.Context) bool {
	_, err := l.R.LookPath("launchctl")
	return err == nil
}

func (l *Launchd) List(ctx context.Context) ([]Item, error) {
	res, err := l.R.Run(ctx, "launchctl", "print", fmt.Sprintf("gui/%d", l.UID))
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("launchctl print: çıkış %d: %s", res.ExitCode, firstLine(res.Stderr))
	}
	dom, err := parseLaunchctlPrint(res.Stdout)
	if err != nil {
		return nil, err
	}

	byLabel := map[string]*Item{}
	var order []string
	add := func(it Item) {
		if _, ok := byLabel[it.Label]; ok {
			return // aynı label iki dizinde: ilk gelen (kullanıcı dizini) kazanır
		}
		byLabel[it.Label] = &it
		order = append(order, it.Label)
	}

	for _, dir := range []string{l.UserDir, l.SystemDir} {
		agents, _ := readAgentDir(dir) // dizin yoksa/okunamazsa sessizce boş
		for _, a := range agents {
			if skipLaunchdLabel(a.Label) {
				continue
			}
			it := Item{Name: a.Label, Label: a.Label, Path: a.Path, State: Stopped, Note: a.Problem}
			if dir == l.SystemDir {
				it.Lock = "/Library/LaunchAgents salt okunur"
			}
			add(it)
		}
	}
	for _, s := range dom.Services {
		if skipLaunchdLabel(s.Label) {
			continue
		}
		if _, ok := byLabel[s.Label]; !ok {
			add(Item{Name: s.Label, Label: s.Label, State: Stopped,
				Lock: "uygulama tarafından yüklenmiş"})
		}
		it := byLabel[s.Label]
		it.State = Loaded
		if s.PID > 0 {
			it.State = Running
			it.PID = s.PID
		}
		if s.LastExit != 0 && s.PID == 0 {
			it.Note = joinNote(it.Note, fmt.Sprintf("son çıkış %d", s.LastExit))
		}
	}

	items := make([]Item, 0, len(order))
	for _, lbl := range order {
		it := byLabel[lbl]
		it.ID = SourceLaunchd + ":" + lbl
		it.Source = SourceLaunchd
		it.Protected = isAppleID(lbl) || strings.HasPrefix(it.Path, "/System/")
		if dom.Disabled[lbl] {
			it.Disabled = true
			it.Note = joinNote(it.Note, "kalıcı olarak disabled")
		}
		items = append(items, *it)
	}
	return items, nil
}

// skipLaunchdLabel başka provider'ların sahip olduğu label'ları ayıklar.
func skipLaunchdLabel(label string) bool {
	return strings.HasPrefix(label, "sh.brew.") || // brew provider
		strings.HasPrefix(label, "homebrew.mxcl.") || // eski brew
		strings.HasPrefix(label, "application.") // çalışan GUI uygulamaları → apps
}

// --- launchctl print gui/<uid> ---

type launchdService struct {
	PID      int
	LastExit int // sayısal değilse 0
	Label    string
}

type launchdDomain struct {
	Services []launchdService
	Disabled map[string]bool // label → kalıcı disabled mı
}

var (
	reSection    = regexp.MustCompile(`^\s*([a-z][a-z -]*?) = \{\s*$`)
	reServiceRow = regexp.MustCompile(`^\s*(-|\d+)\s+(\S+)\s+(\S.*?)\s*$`)
	reDisabled   = regexp.MustCompile(`^\s*"(.+)"\s*=>\s*(enabled|disabled|true|false)\s*$`)
)

// parseLaunchctlPrint yalnızca "services" ve "disabled services" bölümlerini
// okur; bilinmeyen bölümleri ve satırları atlar.
func parseLaunchctlPrint(data []byte) (launchdDomain, error) {
	dom := launchdDomain{Disabled: map[string]bool{}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	section, depth := "", 0
	foundServices := false
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if section == "" {
			if m := reSection.FindStringSubmatch(line); m != nil && leadingTabs(line) == 1 {
				switch m[1] {
				case "services", "disabled services":
					section, depth = m[1], 1
					if section == "services" {
						foundServices = true
					}
				}
			}
			continue
		}
		// bölüm içindeyiz: iç içe blokları say, kapanışta çık
		if strings.HasSuffix(trimmed, "{") {
			depth++
			continue
		}
		if trimmed == "}" {
			depth--
			if depth == 0 {
				section = ""
			}
			continue
		}
		if depth != 1 {
			continue
		}
		switch section {
		case "services":
			m := reServiceRow.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			pid, _ := strconv.Atoi(m[1]) // "-" → 0
			last, _ := strconv.Atoi(m[2])
			dom.Services = append(dom.Services, launchdService{PID: pid, LastExit: last, Label: m[3]})
		case "disabled services":
			if m := reDisabled.FindStringSubmatch(line); m != nil {
				dom.Disabled[m[1]] = m[2] == "disabled" || m[2] == "true"
			}
		}
	}
	if err := sc.Err(); err != nil {
		return dom, fmt.Errorf("launchctl print okunamadı: %w", err)
	}
	if !foundServices {
		return dom, fmt.Errorf("launchctl print çıktısında 'services' bölümü bulunamadı (format değişmiş olabilir)")
	}
	return dom, nil
}

func leadingTabs(s string) int {
	n := 0
	for n < len(s) && s[n] == '\t' {
		n++
	}
	return n
}

// --- plist ---

type agentPlist struct {
	Label   string
	Path    string
	Problem string // okunamadıysa ya da Label yoksa açıklama
}

func readAgentDir(dir string) ([]agentPlist, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []agentPlist
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".plist") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		out = append(out, readAgentPlist(path))
	}
	return out, nil
}

func readAgentPlist(path string) agentPlist {
	a := agentPlist{Path: path, Label: strings.TrimSuffix(filepath.Base(path), ".plist")}
	data, err := os.ReadFile(path)
	if err != nil {
		a.Problem = "plist okunamadı"
		return a
	}
	var p struct {
		Label string `plist:"Label"`
	}
	if _, err := plist.Unmarshal(data, &p); err != nil {
		a.Problem = "plist bozuk"
		return a
	}
	if p.Label == "" {
		a.Problem = "plist'te Label yok"
		return a
	}
	a.Label = p.Label
	return a
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
