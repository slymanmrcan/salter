// Package state salter'ın değiştirdiği öğeleri ve değişiklikten ÖNCEKİ
// durumlarını state.json'da tutar; restore (F5) buna göre geri alır.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/slymanmrcan/salter/internal/provider"
)

const Version = 1

// Change bir öğede salter'ın yaptığı değişikliktir.
type Change struct {
	ID      string          `json:"id"`
	Source  string          `json:"source"`
	Name    string          `json:"name"`
	Label   string          `json:"label,omitempty"` // launchd label / bundle id (listede olmayan uygulamayı geri açmak için)
	Action  provider.Action `json:"action"`          // son uygulanan aksiyon
	Before  provider.State  `json:"before"`          // salter ilk dokunmadan önceki durum
	Profile string          `json:"profile,omitempty"`
	At      time.Time       `json:"at"`
}

type State struct {
	Version int      `json:"version"`
	Changes []Change `json:"changes"`
}

// Path $XDG_STATE_HOME/salter/state.json, yoksa ~/.local/state/salter/state.json.
func Path() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "salter", "state.json")
}

// Load dosyayı okur; yoksa boş state döner.
func Load(path string) (*State, error) {
	st := &State{Version: Version}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, fmt.Errorf("%s bozuk: %w", path, err)
	}
	if st.Version != Version {
		return nil, fmt.Errorf("%s: bilinmeyen sürüm %d", path, st.Version)
	}
	return st, nil
}

// Record bir değişikliği ekler. Öğe zaten kayıtlıysa ilk "Before" korunur:
// restore her zaman salter dokunmadan önceki duruma döner.
func (s *State) Record(c Change) {
	for i := range s.Changes {
		if s.Changes[i].ID == c.ID {
			c.Before = s.Changes[i].Before
			s.Changes[i] = c
			return
		}
	}
	s.Changes = append(s.Changes, c)
}

// Remove id'li kaydı siler.
func (s *State) Remove(id string) {
	s.Changes = slices.DeleteFunc(s.Changes, func(c Change) bool { return c.ID == id })
}

// ChangeEqual iki değişikliğin tüm alanlarıyla birebir aynı olup olmadığını söyler.
func ChangeEqual(a, b Change) bool {
	return a.ID == b.ID &&
		a.Source == b.Source &&
		a.Name == b.Name &&
		a.Label == b.Label &&
		a.Action == b.Action &&
		a.Before == b.Before &&
		a.Profile == b.Profile &&
		a.At.Equal(b.At)
}

// RemoveIfMatch yalnızca id'li kayıt expected ile birebir aynıysa siler;
// başka bir oturum aynı öğe için yeni kayıt yazdıysa ona dokunmaz.
func (s *State) RemoveIfMatch(expected Change) bool {
	removed := false
	s.Changes = slices.DeleteFunc(s.Changes, func(c Change) bool {
		if c.ID == expected.ID && ChangeEqual(c, expected) {
			removed = true
			return true
		}
		return false
	})
	return removed
}

// Persist kayıt varsa atomik yazar, yoksa dosyayı siler (restore sonrası temizlik).
func (s *State) Persist(path string) error {
	if len(s.Changes) == 0 {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return s.Save(path)
}

// Equal iki state'in sürüm ve kayıtlarının birebir aynı olup olmadığını söyler.
func (s *State) Equal(other *State) bool {
	if s == nil || other == nil {
		return s == other
	}
	if s.Version != other.Version {
		return false
	}
	return slices.EqualFunc(s.Changes, other.Changes, ChangeEqual)
}

// WithLock state dizini üzerinde süreçler arası özel flock kilidi alır.
// Dizinin kendisi kilitlendiği için fazladan .lock dosyası bırakmaz.
func WithLock(path string, fn func() error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	fd := int(f.Fd())
	for {
		if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return fmt.Errorf("state kilidi alınamadı: %w", err)
		}
		break
	}
	defer syscall.Flock(fd, syscall.LOCK_UN)
	return fn()
}

// Update state.json dosyasını kilit altında yeniden okur, fn ile günceller ve
// diske yazar (kayıt kalmadıysa siler). Eşzamanlı TUI/CLI yazımlarında kayıt
// kaybını önler.
func Update(path string, fn func(*State) error) (*State, error) {
	var st *State
	err := WithLock(path, func() error {
		var err error
		st, err = Load(path)
		if err != nil {
			return err
		}
		if err := fn(st); err != nil {
			return err
		}
		return st.Persist(path)
	})
	return st, err
}

// Archive mevcut state'in bir kopyasını aynı dizine state-<zaman>.json olarak
// yazar. Aynı saniyede tekrar çağrılırsa -2, -3… son ekiyle yeni dosya açar;
// mevcut arşivin üstüne asla yazmaz.
func (s *State) Archive(path string, now time.Time) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", err
	}
	base := "state-" + now.Format("20060102-150405")
	for i := 1; i < 1000; i++ {
		name := base + ".json"
		if i > 1 {
			name = fmt.Sprintf("%s-%d.json", base, i)
		}
		dst := filepath.Join(dir, name)
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(append(data, '\n')); err != nil {
			f.Close()
			os.Remove(dst)
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(dst)
			return "", err
		}
		return dst, nil
	}
	return "", fmt.Errorf("arşiv dosya adı üretilemedi (%s)", base)
}

// Save atomik yazar (geçici dosya + rename), dizini 0700 açar.
func (s *State) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
