// Package config ~/.config/salter/config.yaml dosyasını okur.
// Dosya yoksa varsayılanlar kullanılır; salter bu dosyayı yalnızca
// `salter config init` ile ve dosya yoksa oluşturur.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	// RefreshInterval TUI'nin hızlı kaynakları yenileme aralığı.
	RefreshInterval time.Duration `yaml:"refresh_interval"`
	// LoginItemsInterval yavaş sfltool okumasının aralığı.
	LoginItemsInterval time.Duration `yaml:"login_items_interval"`
	// Confirm false ise aç/kapa işlemleri onay sormadan uygulanır.
	Confirm bool `yaml:"confirm"`
	// Profiles ad → profil.
	Profiles map[string]Profile `yaml:"profiles"`
}

// Profile tek hamlede açılıp kapatılacak öğelerdir. Hedef düz ad (caddy,
// orbstack) ya da tam id (brew:caddy, launchd:com.x.y) olabilir.
type Profile struct {
	Name        string   `yaml:"-"`
	Description string   `yaml:"description"`
	Start       []string `yaml:"start"`
	Stop        []string `yaml:"stop"`
}

func Default() Config {
	return Config{RefreshInterval: 3 * time.Second, LoginItemsInterval: 5 * time.Minute, Confirm: true}
}

// Path $XDG_CONFIG_HOME/salter/config.yaml, yoksa ~/.config/salter/config.yaml.
func Path() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "salter", "config.yaml")
}

// Load dosyayı okur. Dosya yoksa hata değildir.
func Load(path string) (Config, error) {
	c := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // yazım hatası (profils, strat) sessizce yok sayılmasın
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Default(), fmt.Errorf("%s: %s", path, yamlError(err))
	}
	if c.RefreshInterval < time.Second {
		return Default(), fmt.Errorf("%s: refresh_interval en az 1s olmalı", path)
	}
	if c.LoginItemsInterval < time.Minute {
		return Default(), fmt.Errorf("%s: login_items_interval en az 1m olmalı", path)
	}
	for name, p := range c.Profiles {
		if err := validateProfile(name, p); err != nil {
			return Default(), fmt.Errorf("%s: %w", path, err)
		}
		p.Name = name
		c.Profiles[name] = p
	}
	return c, nil
}

var (
	reUnknownField = regexp.MustCompile(`^line (\d+): field (\S+) not found in type \S+$`)
	reBadValue     = regexp.MustCompile("^line (\\d+): cannot unmarshal !!\\w+ `(.*)` into (\\S+)$")
	reSyntax       = regexp.MustCompile(`^yaml: line (\d+): (.*)$`)
)

// yamlError YAML kütüphanesinin İngilizce hatalarını kullanıcıya anlaşılır
// Türkçe satırlara çevirir; tanımadığını olduğu gibi bırakır.
func yamlError(err error) string {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		if m := reSyntax.FindStringSubmatch(err.Error()); m != nil {
			return fmt.Sprintf("YAML söz dizimi hatası, satır %s (%s)", m[1], m[2])
		}
		return "YAML okunamadı: " + err.Error()
	}
	var lines []string
	for _, e := range te.Errors {
		if m := reUnknownField.FindStringSubmatch(e); m != nil {
			lines = append(lines, fmt.Sprintf("satır %s: bilinmeyen anahtar %q", m[1], m[2]))
		} else if m := reBadValue.FindStringSubmatch(e); m != nil {
			lines = append(lines, fmt.Sprintf("satır %s: %q geçersiz, beklenen: %s", m[1], m[2], typeHint(m[3])))
		} else {
			lines = append(lines, e)
		}
	}
	return strings.Join(lines, "; ")
}

func typeHint(goType string) string {
	switch goType {
	case "time.Duration":
		return "süre (ör. 3s, 5m)"
	case "bool":
		return "true ya da false"
	case "string":
		return "metin"
	case "[]string":
		return "liste (ör. [caddy, orbstack])"
	}
	if strings.HasPrefix(goType, "map[") || strings.HasPrefix(goType, "config.") {
		return "anahtar: değer bloğu"
	}
	return goType
}

func validateProfile(name string, p Profile) error {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, " \t") {
		return fmt.Errorf("profil adı %q geçersiz (boşluk olmamalı)", name)
	}
	if len(p.Start)+len(p.Stop) == 0 {
		return fmt.Errorf("profil %q: start ya da stop listesi boş", name)
	}
	seen := map[string]string{}
	for list, targets := range map[string][]string{"start": p.Start, "stop": p.Stop} {
		for _, t := range targets {
			if strings.TrimSpace(t) == "" {
				return fmt.Errorf("profil %q: %s listesinde boş hedef", name, list)
			}
			if prev, ok := seen[t]; ok {
				if prev == list {
					return fmt.Errorf("profil %q: %q %s listesinde iki kez var", name, t, list)
				}
				return fmt.Errorf("profil %q: %q hem start hem stop listesinde", name, t)
			}
			seen[t] = list
		}
	}
	return nil
}

// ProfileList profilleri ada göre sıralı döner.
func (c Config) ProfileList() []Profile {
	var out []Profile
	for _, p := range c.Profiles {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Profile) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Example `salter config init`in yazdığı örnek dosyadır.
const Example = `# salter ayarları
refresh_interval: 3s       # TUI yenileme aralığı (en az 1s)
login_items_interval: 5m   # Giriş Öğeleri (sfltool, yavaş) okuma aralığı (en az 1m)
confirm: true              # aç/kapa öncesi onay sor

# Profiller: tek hamlede açılıp kapatılacak öğeler.
# Hedef düz ad (caddy, orbstack) ya da tam id (brew:caddy, launchd:com.ornek.ajan).
# Ad birden fazla öğeyle eşleşirse tam id yazman istenir.
# Önce stop, sonra start listesi uygulanır.
# Güvenlik için örnek profiller varsayılan olarak yorum satırındadır;
# kullanmak istediklerini kendi makinene göre açıp düzenle.
# UYARI: orbstack'i durdurmak çalışan tüm container'ları kapatır.
# profiles:
#   odak:
#     description: Ağır arka plan işlerini kapat
#     stop: [orbstack]
#   gelistirme:
#     description: Geliştirme servislerini aç
#     start: [orbstack, caddy]
`

// WriteExample örnek dosyayı yalnızca dosya YOKSA oluşturur; varsa asla üstüne yazmaz.
func WriteExample(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s zaten var; üstüne yazılmadı", path)
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(Example); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
