# salter

[![CI](https://github.com/slymanmrcan/salter/actions/workflows/ci.yml/badge.svg)](https://github.com/slymanmrcan/salter/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
![Platform: macOS](https://img.shields.io/badge/platform-macOS%2014%2B-lightgrey)

Mac'te arka planda neyin çalıştığını tek ekranda gösteren, istediğini güvenle açıp kapatan yerel bir araç (**TUI + CLI + macOS Menü Çubuğu**).

Tek listede:

| Kaynak | Ne gösterir | Ne yapabilir |
|---|---|---|
| **launchd** | `~/Library/LaunchAgents` ajanları (ve bilgi için `/Library/LaunchAgents`) | yükle / kaldır, kalıcı disable / enable |
| **brew** | `brew services` | start / stop |
| **OrbStack** | OrbStack + Docker | start / stop (`-f` asla) |
| **Uygulamalar** | menü çubuğu ve arka plan uygulamaları, CPU / RAM | kibarca kapat (`quit`, kill yok) |
| **Giriş Öğeleri** | Sistem Ayarları › Giriş Öğeleri (`sfltool dumpbtm`) | salt okunur; diğer satırlara "arka plan izni kapalı" notu düşer |

## Gereksinimler

- macOS (macOS 27.2'de geliştirildi ve test edildi, arm64)
- Go 1.27+
- İsteğe bağlı: Homebrew, OrbStack (`orbctl`). Yoksa o kaynak "kullanılamıyor" görünür, diğerleri çalışır.

## Kurulum

Depo klasöründe:

```bash
go install ./cmd/salter     # $(go env GOPATH)/bin/salter
```

ya da yalnızca derlemek için:

```bash
go build -o salter ./cmd/salter
```

## Hızlı başlangıç

```bash
salter                      # TUI
salter list                 # tablo olarak bir kez listele
salter stop brew:caddy      # komutu gösterir, onay ister, sonra yeni durumu okur
salter stop brew:caddy --dry-run   # hiçbir şey çalıştırmadan ne yapılacağını göster
```

Öğe id'leri `kaynak:ad` biçimindedir: `brew:mailpit`, `launchd:com.ornek.ajan`, `apps:com.mowglii.ItsycalApp`, `orbstack`. Yanlış yazarsan salter benzer id'leri önerir.

## TUI tuşları

| Tuş | İş |
|---|---|
| `j` / `k`, `↓` / `↑` | gezin |
| `g` / `G` | başa / sona |
| `ctrl+d` / `ctrl+u` | yarım sayfa aşağı / yukarı |
| `/` | filtre (`enter` uygula, `esc` temizle) |
| `a` | korumalı `com.apple.*` öğeleri göster / gizle |
| `r` | şimdi yenile (Giriş Öğeleri dahil) |
| `space` | aç / kapa (durumuna göre başlat ya da durdur) |
| `d` | launchd ajanını kalıcı kapat / aç (disable / enable) |
| `p` | profil seç → önizle → onayla |
| `R` | restore: salter'ın start/stop'larını önceki haline döndür (önizle → onayla) |
| `?` | yardım |
| `q` | çık |

İşaretler: `●` çalışıyor / etkin · `◐` yüklü, süreç yok · `○` durmuş · `✗` hata · `🔒` kilitli (salter dokunmaz).

## CLI

```text
salter list [--json] [--all] [--login-items]
salter start|stop <id> [--yes]
salter disable|enable <id> [--yes]     # yalnızca launchd, kalıcı
salter profile list
salter profile apply <ad> [--yes]
salter restore [--yes]
salter config init
salter help
```

- `--dry-run` her komutta geçerlidir ve argümanların herhangi bir yerine yazılabilir. Hiçbir komut çalışmaz, state dosyasına yazılmaz.
- `--yes` onayı atlar.
- `--login-items` Giriş Öğeleri'ni de okur. `sfltool` 10-30 sn sürdüğü için `list` bunu varsayılan olarak yapmaz; TUI arka planda ve seyrek okur.
- Çıkış kodları: `0` başarı, `1` hata, `2` yanlış kullanım.

## Config

Dosya yoksa varsayılanlar kullanılır. Örnek dosyayı oluşturmak için (varsa üstüne yazmaz):

```bash
salter config init
```

Konum: `$XDG_CONFIG_HOME/salter/config.yaml`, yoksa `~/.config/salter/config.yaml`.

```yaml
refresh_interval: 3s       # TUI yenileme aralığı (en az 1s)
login_items_interval: 5m   # Giriş Öğeleri okuma aralığı (en az 1m)
confirm: true              # aç/kapa öncesi onay sor

profiles:
  odak:
    description: Ağır arka plan işlerini kapat
    stop: [orbstack]
  gelistirme:
    description: Geliştirme servislerini aç
    start: [orbstack, caddy]
```

Bilinmeyen anahtarlar (ör. `profils`, `strat`) hata verir; yazım hatası sessizce yok sayılmaz.

## Profiller, restore ve ağ uyarıları

Profil, tek hamlede açılıp kapatılacak öğelerin listesidir. Hedef düz ad (`caddy`) ya da tam id (`brew:caddy`) olabilir; ad birden fazla öğeyle eşleşirse tam id istenir.

`salter profile apply <ad>` önce bir önizleme gösterir: değişecek / zaten öyle / bulunamadı / yapılamaz. Onaydan sonra önce `stop`, sonra `start` listesini uygular.

salter'ın yaptığı her **start / stop** (profil, TUI'de `space`, `salter start|stop`) öğenin **önceki durumunu** hemen state dosyasına yazar. State işlemden önce okunur; dosya bozuksa hiçbir şey çalıştırılmaz. Bir öğe birden çok kez değişirse ilk önceki durum korunur. `disable` / `enable` kaydedilmez: bunlar bilinçli, kalıcı değişikliklerdir.

`salter restore` (TUI'de `R`) bu kayda bakıp her şeyi salter dokunmadan önceki haline döndürür:

- Önce state arşivlenir (`state-<zaman>.json`).
- Geri dönen öğeler kayıttan silinir. Hepsi dönünce `state.json` da silinir.
- Bulunamayan ya da başarısız olanlar kayıtta kalır; `salter restore` tekrar denenebilir.
- Kapatılmış uygulamalar `open -g -b <bundle id>` ile arka planda yeniden açılır.

State konumu: `$XDG_STATE_HOME/salter/state.json`, yoksa `~/.local/state/salter/state.json`.

Bir servis başlatıldıktan yaklaşık 1 sn sonra salter onun dinlediği TCP portlarına bakar (`lsof`, salt okunur) ve uyarır:

- tüm ağ arayüzlerinde dinliyorsa (`*:8025` gibi): yerel ağdan erişilebilir;
- aynı portu başka bir süreç de dinliyorsa (ör. aynı servisin bir Docker/OrbStack container'ı).

Geç açılan portlar bu kontrolü kaçırabilir; uyarı yalnızca bilgidir, hiçbir şeyi engellemez.

## Güvenlik

salter gerçek servisleri açıp kapattığı için şu kurallar kodda zorunludur:

- **Tek kapı.** Her aç/kapa aynı kontrolden geçer. Kontrolü geçemeyen öğe için komut bile üretilmez.
- **Korumalı öğeler.** `com.apple.*` ve sistem öğeleri, `/Library/LaunchAgents` (root'a ait) ve başka uygulamaların yüklediği ajanlar kilitlidir.
- **Öz koruma.** Claude, salter'ın kendi üst süreçleri ve içinde çalıştığı terminal uygulaması kilitlidir.
- **sudo asla çalıştırılmaz.** Root gereken öğede komut yalnızca gösterilir.
- **Kill yok.** Uygulamalara kibarca `quit` denir. Süreçler salt okunurdur.
- **Komut enjeksiyonu yok.** Komuta giden adlar beyaz listeden geçer; seçenek ya da AppleScript enjeksiyonu reddedilir.
- **launchd yükleme sınırları.** Yükleme yalnızca `~/Library/LaunchAgents` içindeki, symlink olmayan ve Label'ı öğeyle aynı plist'ten yapılır.
- **Onay ve dry-run.** Her değişiklikten önce komut gösterilir ve onay istenir. `--dry-run` hiçbir şeyi çalıştırmaz.
- **Hata izolasyonu.** Bir kaynağın okunamaması diğerlerini etkilemez; o kaynak hata satırı olarak görünür.

## Bilinen davranışlar

- `brew services start` servisi girişte otomatik başlayacak şekilde de kaydeder; `stop` bu kaydı siler.
- launchd "başlat" = yükle (`bootstrap`). `kickstart` kullanılmaz: zamanlanmış bir işi hemen çalıştırırdı.
- Kaldırılan (`bootout`) bir ajan bir sonraki girişte yine yüklenir. Kalıcı kapatmak için `d` / `salter disable`.
- Uygulamayı ilk kapatışta macOS bir kez Otomasyon izni sorabilir.
- `orbctl stop` OrbStack'teki tüm container'ları durdurur.

## Geliştirme

```bash
make check          # gofmt, go vet, staticcheck, go test ve Swift testleri
make vuln           # govulncheck güvenlik taraması
make build          # ./salter CLI/TUI derle
make macos-build    # dist/Salter.app menü çubuğu paketini oluştur
make macos-dry      # Salter.app'i güvenli --dry-run modunda başlat
```

Katkı kuralları için [CONTRIBUTING.md](CONTRIBUTING.md), güvenlik politikası için [SECURITY.md](SECURITY.md) dosyasına bakın.

### macOS Menü Çubuğu (`Salter.app`)

`macos/` altında mevcut Go çekirdeğini kullanan native SwiftUI (`MenuBarExtra`) menü çubuğu uygulaması bulunur:

- Dock'ta görünmez (`LSUIElement = true`); panel kapalıyken arka planda tarama yapmaz.
- Açık uygulamaları gerçek ikonlarıyla, varsayılan olarak en yüksek RAM'den aşağıya listeler (CPU / RAM başlıklarıyla sıralama değişir; ölçümler ana sürece aittir).
- Kapatma işlemi mevcut Go `salter stop` güvenlik kapısından geçer (`confirm: true` iken satır içi onay ister, kilitli/korumalı öğelere dokunmaz, zorla kapatma/sudo yapmaz).

Dış komutların hepsi `internal/runner` üzerinden geçer. Testlerde `runner.Fake` kullanılır; parser testleri `testdata/macos27/` altındaki gerçek (maskelenmiş) çıktılarla çalışır. Geliştirme sürecinin ayrıntıları ve kararlar [`kanban.md`](kanban.md) dosyasında.

## Lisans

[MIT](LICENSE)
