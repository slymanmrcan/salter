package provider

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/slymanmrcan/salter/internal/runner"
)

// Apps çalışan GUI ve menü çubuğu uygulamalarını `lsappinfo list` ile listeler.
// lsappinfo izin (TCC) penceresi açmaz; System Events kullanılmaz.
type Apps struct{ R runner.Runner }

func (a *Apps) Name() string { return SourceApps }

func (a *Apps) Available(context.Context) bool {
	_, err := a.R.LookPath("lsappinfo")
	return err == nil
}

func (a *Apps) List(ctx context.Context) ([]Item, error) {
	res, err := a.R.Run(ctx, "lsappinfo", "list")
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("lsappinfo: çıkış %d: %s", res.ExitCode, firstLine(res.Stderr))
	}
	apps, err := parseLsappinfo(res.Stdout)
	if err != nil {
		return nil, err
	}
	var items []Item
	seen := map[string]bool{}
	for _, ap := range apps {
		// BackgroundOnly süreçler uygulama değil; OrbStack kendi provider'ında.
		if ap.Type != "Foreground" && ap.Type != "UIElement" {
			continue
		}
		if ap.BundleID == orbStackBundleID {
			continue
		}
		// Başka bir .app'in içindeki helper'lar (Claude Helper, Karabiner servisleri):
		// ana uygulama ya da launchd satırı zaten gösteriyor.
		if isNestedApp(ap.BundlePath) {
			continue
		}
		key := ap.BundleID
		if key == "" {
			key = ap.BundlePath
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		it := Item{
			ID:     SourceApps + ":" + key,
			Name:   ap.Name,
			Source: SourceApps,
			State:  Running,
			PID:    ap.PID,
			Label:  ap.BundleID,
			Path:   ap.BundlePath,
		}
		if ap.Type == "UIElement" {
			it.Note = "menü çubuğu / arka plan"
		}
		it.Protected = isAppleID(ap.BundleID) || strings.HasPrefix(ap.BundlePath, "/System/")
		if ap.BundleID == "" {
			it.Lock = "bundle id yok"
		}
		items = append(items, it)
	}
	return items, nil
}

type lsApp struct {
	Name       string
	BundleID   string
	BundlePath string
	PID        int
	Type       string // Foreground, UIElement, BackgroundOnly
}

var (
	reLsHeader = regexp.MustCompile(`^\s*\d+\)\s+"(.*)"\s+ASN:`)
	reLsBundle = regexp.MustCompile(`^\s*bundleID=(?:"(.*)"|\[ NULL \])`)
	reLsPath   = regexp.MustCompile(`^\s*bundle path="(.*)"`)
	reLsPID    = regexp.MustCompile(`^\s*pid = (\d+)`)
	reLsType   = regexp.MustCompile(`\btype="([A-Za-z]+)"`)
)

func parseLsappinfo(data []byte) ([]lsApp, error) {
	var apps []lsApp
	var cur *lsApp
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := reLsHeader.FindStringSubmatch(line); m != nil {
			if cur != nil {
				apps = append(apps, *cur)
			}
			cur = &lsApp{Name: m[1]}
			continue
		}
		if cur == nil {
			continue
		}
		if m := reLsBundle.FindStringSubmatch(line); m != nil {
			cur.BundleID = m[1]
		} else if m := reLsPath.FindStringSubmatch(line); m != nil {
			cur.BundlePath = m[1]
		} else if m := reLsPID.FindStringSubmatch(line); m != nil {
			cur.PID, _ = strconv.Atoi(m[1])
			if t := reLsType.FindStringSubmatch(line); t != nil {
				cur.Type = t[1]
			}
		}
	}
	if cur != nil {
		apps = append(apps, *cur)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("lsappinfo çıktısı okunamadı: %w", err)
	}
	if len(apps) == 0 && len(bytes.TrimSpace(data)) > 0 {
		return nil, fmt.Errorf("lsappinfo çıktısı tanınmadı (format değişmiş olabilir)")
	}
	return apps, nil
}

func isNestedApp(path string) bool {
	i := strings.Index(path, ".app/")
	return i >= 0 && strings.Contains(path[i+5:], ".app")
}
