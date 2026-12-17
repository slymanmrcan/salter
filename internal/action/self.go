package action

import (
	"os"
	"strings"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/slymanmrcan/salter/internal/provider"
)

// Self salter'ın kendini (ve onu çalıştıran terminali / Claude'u) kapatmasını
// engellemek için bilinmesi gerekenlerdir.
type Self struct {
	PIDs      map[int]bool    // salter ve tüm üst süreçleri (launchd hariç)
	AppPaths  map[string]bool // üst süreçlerin içinde çalıştığı .app paketleri
	BundleIDs map[string]bool // __CFBundleIdentifier (terminal uygulaması)
}

// Her zaman kilitli: Claude'u kapatmak bu oturumu öldürür.
var protectedPrefixes = []string{"com.anthropic."}

// Bilinen terminal / editör TERM_PROGRAM ve LC_TERMINAL değerlerinin macOS
// bundle kimlikleri (tmux/screen içindeyken üst süreç zinciri kopsa bile korur).
var termBundleIDs = map[string]string{
	"ghostty":        "com.mitchellh.ghostty",
	"iterm.app":      "com.googlecode.iterm2",
	"iterm2":         "com.googlecode.iterm2",
	"apple_terminal": "com.apple.Terminal",
	"warpterminal":   "dev.warp.Warp-Stable",
	"wezterm":        "com.github.wez.wezterm",
	"kitty":          "net.kovidgoyal.kitty",
	"alacritty":      "org.alacritty",
	"hyper":          "co.zeit.hyper",
	"vscode":         "com.microsoft.VSCode",
	"zed":            "dev.zed.Zed",
}

// DetectSelf süreç ağacında yukarı yürüyerek salter'ın üst süreçlerini ve
// içinde çalıştıkları uygulama paketlerini bulur. Hata olursa bulabildiğiyle
// yetinir; Claude koruması her durumda geçerlidir.
func DetectSelf() Self {
	s := Self{PIDs: map[int]bool{}, AppPaths: map[string]bool{}, BundleIDs: map[string]bool{}}
	pid := os.Getpid()
	for i := 0; pid > 1 && i < 64; i++ {
		s.PIDs[pid] = true
		p, err := process.NewProcess(int32(pid))
		if err != nil {
			break
		}
		if exe, err := p.Exe(); err == nil {
			if app := appBundle(exe); app != "" {
				s.AppPaths[app] = true
			}
		}
		ppid, err := p.Ppid()
		if err != nil {
			break
		}
		pid = int(ppid)
	}
	s.addEnv(os.Getenv)
	return s
}

func (s *Self) addEnv(getenv func(string) string) {
	if id := strings.TrimSpace(getenv("__CFBundleIdentifier")); id != "" {
		s.BundleIDs[id] = true
	}
	for _, key := range []string{"TERM_PROGRAM", "LC_TERMINAL"} {
		if v := strings.ToLower(strings.TrimSpace(getenv(key))); v != "" {
			if id, ok := termBundleIDs[v]; ok {
				s.BundleIDs[id] = true
			}
		}
	}
}

// appBundle bir çalıştırılabilir yolundan en dıştaki .app paketini çıkarır:
// /Applications/Ghostty.app/Contents/MacOS/ghostty → /Applications/Ghostty.app
func appBundle(exe string) string {
	i := strings.Index(exe, ".app/")
	if i < 0 {
		return ""
	}
	return exe[:i+4]
}

// Reason öğe salter'ın kendisine/çalıştığı ortama aitse kilit nedenini döner.
func (s Self) Reason(it provider.Item) string {
	for _, p := range protectedPrefixes {
		if strings.HasPrefix(it.Label, p) || strings.HasPrefix(it.Name, p) {
			return "Claude: kapatmak bu oturumu sonlandırır"
		}
	}
	if it.PID > 0 && s.PIDs[it.PID] {
		return "salter'ı çalıştıran süreç"
	}
	if it.Source == provider.SourceApps && (s.AppPaths[it.Path] || s.BundleIDs[it.Label]) {
		return "salter'ın çalıştığı uygulama (terminal)"
	}
	return ""
}

// Mark kilit nedenini listedeki öğelere işler (TUI'de 🔒 görünsün diye).
// Executor bu işaretten bağımsız olarak Reason'ı yeniden kontrol eder.
func (s Self) Mark(groups []provider.Group) {
	for gi := range groups {
		for ii := range groups[gi].Items {
			it := &groups[gi].Items[ii]
			if it.Lock == "" {
				it.Lock = s.Reason(*it)
			}
		}
	}
}
