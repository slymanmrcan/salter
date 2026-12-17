# salter — kanban

Arka plan servislerini (launchd, brew services, OrbStack, login items, uygulamalar) tek panelden görüp açıp kapatan Go TUI.
Kural: her faz sonunda **çalıştır → test et → kısa özet → bu dosyayı güncelle**. Bir sonraki faza kullanıcı onayıyla geçilir.

## Pano

| Backlog | Yapılıyor | Bitti |
|---|---|---|
| — | — | F0 Keşif ✅ |
| | | F1 Provider + `salter list` ✅ |
| | | F2 TUI (salt okunur) ✅ |
| | | F3 Aç/kapa ✅ |
| | | F4 Profiller ✅ |
| | | F5 Restore ✅ |
| | | F6 Cila ✅ |
| | | F7 Ekler ✅ |
| | | F8 Sertleştirme + `Makefile` ✅ |
| | | macOS Menü Çubuğu v1 (`Salter.app`) ✅ |

Simgeler: ✅ bitti · 🔨 yapılıyor · ⬜ bekliyor · ⚠️ sistemi değiştirir, **önce sorulur**

## Ortam (2026-12-10 itibarıyla)

- macOS 27.2.1 (26B131), arm64
- Go 1.27.3, Homebrew 7.0.20
- `orbctl`, `launchctl`, `sfltool`, `osascript` mevcut
- Proje klasörü boş, git yok

---

## Güvenlik kuralları (tüm fazlarda geçerli)

1. `com.apple.*` ve SIP korumalı her şey **kilitli + salt okunur**. Kodda tek bir `IsProtected()` kontrolü; Start/Stop bu kontrolü geçmeden runner'a ulaşamaz.
2. **sudo asla otomatik çalıştırılmaz.** Root gereken öğe "sudo gerekir" olarak işaretlenir, komut kullanıcıya gösterilir, o kadar.
3. Her destructive işlemden önce onay (config'ten kapatılabilir). `--dry-run` her yerde çalışır ve hiçbir komutu gerçekten çalıştırmaz.
4. Tüm dış komutlar tek `Runner` interface'inden geçer → testlerde `FakeRunner`, dry-run'da `DryRunRunner` (sadece loglar).
5. Parse hatası TUI'yi çökertmez; ilgili provider `error` durumuna düşer, diğerleri çalışmaya devam eder.
6. Geliştirme sırasında gerçek aç/kapa testi **sadece kullanıcının seçtiği zararsız bir hedefte** yapılır.

---

## F0 — Keşif (salt okunur) ✅

Amaç: parser'ları tahminle değil gerçek çıktıyla yazmak. Hiçbir şey değiştirilmez.

- [x] `launchctl list` çıktısını incele
- [x] `launchctl print gui/$UID` çıktısını incele (format değişken, büyük çıktı)
- [x] `launchctl print gui/$UID/<örnek-label>` tek servis detayı
- [x] `~/Library/LaunchAgents` ve `/Library/LaunchAgents` plist'lerini listele, birkaçını `plutil -p` ile oku
- [x] `brew services list --json` çıktısını incele
- [x] `orbctl status` (ve `orbctl version`) çıktısını incele
- [x] `sfltool dumpbtm` sudo'suz dene → çalışıyor mu, hata mesajı ne?
- [x] Örnek çıktıları `testdata/` altına kaydet (kişisel yol/kullanıcı adı varsa maskele)
- [x] Bulguları bu dosyanın "Keşif notları" bölümüne yaz

## F1 — Proje iskeleti + provider katmanı + `salter list` ✅

- [x] `go mod init` + klasör yapısı (`cmd/salter`, `internal/runner`, `internal/provider/...`, `internal/config`)
- [x] `Runner` interface + gerçek runner + `FakeRunner`
- [x] `Item` tipi: id (`kaynak:ad`), ad, kaynak, durum, CPU/RAM, protected, needsSudo
- [x] `Provider` interface: `Name()`, `Available()`, `List()`, `Start()`, `Stop()`, `Status()`
- [x] launchd provider (sadece List/Status)
- [x] brew provider (sadece List/Status)
- [x] orbstack provider (yoksa `Available()=false`)
- [x] btm provider (sfltool; root yoksa salt okunur / "kullanılamıyor")
- [x] process/app provider (gopsutil CPU%/RAM)
- [x] Parser testleri `testdata/` örnekleriyle + bozuk/boş girdi testleri
- [x] `salter list` (tablo) ve `salter list --json`
- **Bitti tanımı:** `go test ./...` yeşil, `salter list` bu Mac'te anlamlı çıktı veriyor.

**F1 notları (2026-12-10)**
- Yapı: `cmd/salter`, `internal/runner` (Exec + Fake), `internal/provider` (tek paket, provider başına bir dosya), `internal/metrics` (gopsutil).
- Provider interface şimdilik `Name/Available/List`. `Start/Stop` F3'te eklenecek (spec'teki `Status` ayrı metot olarak gereksiz: `List` durumu zaten veriyor).
- 17 test: parser'lar gerçek çıktılarla + bozuk/eksik girdi, fake runner ile provider'lar, panik/hata izolasyonu.
- **`sfltool dumpbtm` 12-26 sn sürüyor** → `salter list` varsayılan olarak okumaz, `--login-items` ile açılır (60 sn zaman aşımı). TUI'de arka planda, seyrek (dakikalar) yenilenmeli.
- Giriş Öğeleri'nde arka plan izni kapalı olan launchd/brew öğelerine not düşülüyor (ollama, epicgames, AppCode).
- Başka bir `.app` içindeki helper'lar (Claude Helper, Karabiner servisleri) apps'te gösterilmiyor; launchd satırları yeterli.
- launchd: plist'i `~/Library/LaunchAgents`'ta olmayan yüklü ajanlar "uygulama tarafından yüklenmiş" diye kilitli.
- `salter list` ~2 sn (CPU için 0.7 sn arayla iki örnek).
- ⚠️ F3 notu: apps listesinde **Claude** var. Kapatmak bu oturumu öldürür → salter'ın kendi üst süreçleri/terminali için koruma düşünülmeli.

## F2 — TUI iskeleti (sadece listeleme) ✅

- [x] Bubble Tea model; kaynağa göre gruplu liste, ●/○, ad, CPU/RAM
- [x] Üstte toplam RAM/CPU özeti, altta tuş yardımı
- [x] j/k/oklar, `/` filtre, `r` yenile, `?` yardım, `q` çık
- [x] Periyodik yenileme (varsayılan 3sn, config'ten)
- [x] Kilitli öğeler görsel olarak ayrışıyor, provider hataları satır olarak görünüyor
- **Bitti tanımı:** TUI açılıyor, hiçbir şeyi değiştirmeden listeyi gösteriyor.

**F2 notları (2026-12-10)**
- Bubble Tea v2 (`charm.land/bubbletea/v2` v2.3.0), Bubbles v2, Lip Gloss v2.
- `internal/config`: dosya yoksa varsayılanlar, salter dosyayı oluşturmaz. Alanlar: `refresh_interval` (3s, en az 1s), `login_items_interval` (5m, en az 1m).
- Giriş Öğeleri (sfltool) ayrı ve seyrek okunuyor; başlıkta "giriş öğeleri okunuyor…" göstergesi. Gelince notları diğer gruplara işleniyor (tekrar eklenmiyor).
- Spec dışı eklenen tuşlar: `a` (korumalıları göster/gizle), `g/G`, `ctrl+d/u`, `esc` (filtreyi temizle).
- Altta seçili öğenin detayı: id · kilit nedeni · plist/uygulama yolu.
- Yenileme sonrası imleç aynı öğede kalıyor; ilk yenileme 1 sn sonra (CPU% için ikinci örnek).
- 9 TUI testi (sahte provider'larla): gezinme, filtre, korumalı gizleme, seçim korunması, hata grubu, notun tek kez eklenmesi, küçük pencere, kaydırma.
- Gerçek terminalde (izole tmux) denendi: liste, filtre, kaydırma, yardım, 3 sn yenileme, `q` ile temiz çıkış.
- `salter list`: kilit nedeni ve not tek sütunda (hizalama düzeldi).

## F3 — Aç/kapa ✅

Önce dry-run, sonra kullanıcı onayıyla tek bir zararsız hedefte gerçek test.

- [x] `--dry-run` global flag (argümanların herhangi bir yerinde) + `runner.DryRun`
- [x] Onay diyaloğu (TUI) + `confirm: true/false` config (varsayılan true)
- [x] brew: `brew services start/stop`
- [x] OrbStack: `orbctl start/stop` (`-f` asla)
- [x] launchd: `launchctl bootout gui/$UID/<label>` / `bootstrap gui/$UID <plist>`
- [x] launchd kalıcı: `disable`/`enable` ayrı aksiyon (`d` tuşu) ⚠️
- [x] Uygulama: `osascript -e 'quit app id "<bundleID>"'` (graceful; kill yok; başlatma yok, elle açılır)
- [x] Süreçler salt okunur kalır (kill yok)
- [x] `space` tuşu bağlanır
- [x] CLI: `salter start|stop|disable|enable <id> [--yes] [--dry-run]` (onay sorar, sonra durumu yeniden okur)
- [x] Claude ve salter'ın kendi süreç zinciri/terminali kilitli
- [x] ⚠️ Gerçek testler (test matrisi): brew, launchd ×2, uygulama geçti; OrbStack ve caddy kullanıcı kararıyla atlandı

**F3 notları (2026-12-10)**
- Tek kapı: `internal/action.Executor`. Provider'lar yalnızca **saf plan** üretir (`Plan(item, action) → komutlar + uyarı`), runner'ı hiç çağırmaz. Executor önce `provider.CheckMutable` (korumalı / `com.apple.*` bayrak unutulsa bile / sudo / Lock) ve `Self.Reason` (Claude, salter'ın üst süreçleri, içinde çalıştığı .app, `__CFBundleIdentifier`) kontrol eder; geçmezse plan bile üretilmez.
- Listeleme her zaman gerçek (salt okunur) runner'la; `--dry-run` yalnızca aksiyon runner'ını `DryRun` yapar.
- Testler: kilitli 14 öğe türü × 4 aksiyon ve gerçek `launchctl print`/`lsappinfo` çıktısındaki tüm kilitli öğeler (100+) → runner'a **0 çağrı**. Mutasyon kontrolü: `CheckMutable` devre dışı bırakılınca 4 test kırılıyor. TUI'de de (onay kapalıyken bile) kilitli öğe için onay ekranı açılmıyor, runner çağrılmıyor.
- Komut argümanına giden adlar beyaz listeden geçer (`^[A-Za-z0-9][A-Za-z0-9@._+-]*$`): seçenek enjeksiyonu (`--all`) ve AppleScript enjeksiyonu (tırnak) reddedilir.
- launchd bootstrap yalnızca: plist tam olarak `~/Library/LaunchAgents` içinde, normal dosya (symlink değil), okunabilir ve Label'ı öğeyle aynı. Kalıcı disabled ise önce enable istenir.
- launchd "start" = yükle (bootstrap). `kickstart` kullanılmıyor: zamanlanmış işi (englishdaily) hemen çalıştırırdı.
- brew `start` girişte otomatik başlatmayı da kaydeder, `stop` kaydı siler → start→stop eski haline döner.
- Sudo gereken öğede komut `sudo …` olarak gösterilir, çalıştırılmaz.
- **Gerçek test 1 — brew mailpit start → stop (2026-12-10, onaylı):** `salter start brew:mailpit --yes` → running (pid, runs=1, kararlı), `salter stop … --yes` → `status: none`, launchd'de yok, `~/Library/LaunchAgents`'ta plist kalmadı, süreç yok; `dev-mailpit-1` container'ı etkilenmedi (healthy). Başlangıç durumuyla birebir aynı. Tek iz: `/opt/homebrew/var/log/mailpit.log` oluştu.
  - Dikkat: 1025/8025 portları OrbStack'teki `dev-mailpit-1` container'ında (`127.0.0.1`). brew mailpit çakışmaya rağmen `*:1025/8025` (tüm arayüzler) üzerinde açıldı → test süresince (~10 sn) LAN'dan erişilebilirdi. Gelecekte salter'ın "port çakışması" uyarısı vermesi F6'da düşünülebilir.
  - Bulunan hata: CLI'da `--yes` id'den sonra yazılınca reddediliyordu (flag paketi ilk konumsal argümanda duruyor). `parseInterspersed` ile düzeltildi + test. Hiçbir komut çalışmadan reddedildiği için zararsızdı.
  - ollama brew testine **uygun değil**: plist'i zaten `~/Library/LaunchAgents`'ta; start→stop o dosyayı siler, eski haline dönmez.
- **Gerçek test paketi (2026-12-10, tek onayla):** kullanıcı her hedefi tek tek sormayı yavaş buldu → güvenli ve kendini geri alan testler tek pakette, her adım doğrulamalı, ilk hatada duran betikle çalıştırıldı.
  - englishdaily bootout → bootstrap: launchd'den kalktı, geri yüklendi (`not running`, plist yolu aynı).
  - englishdaily disable → enable: disabled listesine yazıldı, kaldırıldı; ajan yüklü kaldı.
  - Itsycal: `osascript quit` ile kapandı (Otomasyon izni penceresi çıkmadı), `open -b` ile geri açıldı.
  - Cila: CLI'da uygulama kapatılınca "listede yok" yerine "kapandı" yazıyor.
  - Kalanlar ayrı karar: OrbStack stop→start (16 container durur), caddy stop→start (siteler kısa süre düşer).
- Dry-run bu Mac'te (gerçek listeyle) tüm matris satırları için denendi; TUI dry-run izole tmux'ta denendi (onay ekranı, `[dry-run] çalıştırılmadı`, Claude 🔒 + reddedildi).

## F4 — Profiller ✅

- [x] `config.yaml` okuma/doğrulama; örnek dosya `salter config init` ile ve **yalnızca dosya yoksa** (O_EXCL; varsa "üstüne yazılmadı" hatası)
- [x] Profil hedefi çözümleme: tam id ya da düz ad (büyük/küçük harf duyarsız); belirsizse tam id listesiyle hata
- [x] Önizleme: değişecek / zaten öyle / bulunamadı / yapılamaz (kilitli, sudo, belirsiz)
- [x] Onaydan sonra uygula; başarılı her değişiklik öncesi-durumuyla hemen `state.json`'a
- [x] TUI'de `p` ile profil seç → önizle → onayla
- [x] `salter profile list`, `salter profile apply <ad>` (+ `--dry-run`, `--yes`)

**F4 notları (2026-12-10)**
- Config formatı: `profiles: { ad: { description, stop: [...], start: [...] } }`. Doğrulama: boş profil, boş hedef, aynı listede tekrar, aynı hedef hem start hem stop → hata.
- Sıra: önce `stop`, sonra `start` (önce kaynak boşalsın).
- Önizleme hiçbir komut çalıştırmaz; "değişecek" adımlar `Executor.Plan`'dan geçer, yani kilitli/korumalı/Claude öğeleri "yapılamaz" görünür ve uygulamada atlanır.
- Uygulama: bir adımın hatası diğerlerini durdurmaz; ama `state.json` yazılamazsa profil **yarıda kesilir** (restore bilgisi kaybolmasın).
- `state.json`: `$XDG_STATE_HOME/salter/state.json` (yoksa `~/.local/state/salter/`), dizin 0700, atomik yazım (temp + rename). Bir öğe tekrar değişirse **ilk önceki durum korunur** → restore hep salter dokunmadan önceki hale döner.
- Şimdilik yalnızca profil değişiklikleri kaydediliyor; tek tek space/CLI start-stop kaydedilmiyor (F5'te karar).
- Profil önizlemesi `confirm: false` olsa da her zaman gösterilir.
- Dry-run: state yazılmaz. Gerçek Mac listesiyle CLI ve izole tmux'ta TUI dry-run denendi (geçici `XDG_CONFIG_HOME`/`XDG_STATE_HOME`; gerçek config'e dokunulmadı).
- Gerçek profil testi F5'teki "apply → restore" satırıyla birlikte yapılacak.
- Hâlâ `~/.config/salter/config.yaml` yok; profilleri kullanmak için `salter config init` + düzenleme.

## F5 — Restore ✅

- [x] `state.json` formatı: zaman damgası + her öğenin önceki durumu (sadece salter'ın değiştirdikleri; F4'te yazıldı, şimdi `label` da var)
- [x] `salter restore` önizleme + onay + uygula (`--yes`, `--dry-run`)
- [x] Restore öncesi state arşivlenir (`state-<zaman>.json`); dönen ya da zaten eski halinde olanlar state'ten silinir, hepsi dönünce `state.json` silinir
- [x] ⚠️ Gerçek test: profil uygula → restore → başlangıç durumuyla karşılaştır (2026-12-10, onaylı)

**F5 notları (2026-12-10)**
- Hedef durum = kayıttaki `before`: running/loaded/error/enabled → başlat, stopped/disabled → durdur, bilinmiyorsa "yapılamaz".
- Restore da tek kapıdan (`Executor`) geçer: korumalı/kilitli öğe restore'da bile çalıştırılmaz.
- Kapatılmış uygulama listede görünmez → kayıttaki bundle id ile `open -g -b <id>` (arka planda açar, odağı çalmaz). Bunun için apps planlayıcısına Start eklendi; TUI'de uygulamalar yalnızca çalışırken listelendiği için pratikte sadece restore kullanır.
- Başarısız / bulunamadı / yapılamaz kayıtlar state'te kalır, sonraki `salter restore` yeniden dener. state güncellenemezse restore yarıda kesilir (arşiv zaten alınmış olur).
- Dry-run: komut çalışmaz, state'e ve arşive dokunulmaz (md5 ile doğrulandı).
- TUI'de restore tuşu yok (kanban'da istenmemişti); F6'da düşünülebilir.
- **Gerçek test (2026-12-10, tek onayla, betikle doğrulamalı):** geçici `XDG_CONFIG_HOME`/`XDG_STATE_HOME` ile `f5test` profili (stop: englishdaily, Itsycal · start: brew mailpit).
  - apply: englishdaily launchd'den kalktı, Itsycal kapandı, mailpit çalıştı; `state.json` 3 kayıtla yazıldı (`before`: loaded / running / stopped).
  - restore: `launchctl bootstrap` (aynı plist yolu), `open -g -b` (Itsycal), `brew services stop` → üçü de başlangıç halinde. `~/Library/LaunchAgents`'ta mailpit plist'i kalmadı, süreç yok; `state.json` silindi, `state-<zaman>.json` arşivi alındı.
  - OrbStack'teki mailpit container'ları etkilenmedi (healthy). Tek iz yine `/opt/homebrew/var/log/mailpit.log`.

## F6 — Cila ✅

- [x] README (kurulum, config örneği, tuşlar, güvenlik kuralları, bilinen davranışlar)
- [x] Hata mesajlarını gözden geçir
- [x] `go vet`, gereksiz kod temizliği

**F6 notları (2026-12-10)**
- Hata yolları dry-run + geçici config ile tek tek tetiklenip okundu.
- CLI: flag paketinin İngilizce çıktısı kapatıldı (`flag provided but not defined`, `Usage of …` iki kez yazılıyordu). Bilinmeyen seçenek / eksik-fazla argüman → `hata: …` + `yardım için: salter help`, **çıkış 2**; diğer hatalar 1. Alt komutlarda `-h` artık yardım gösteriyor (önce `hata: flag: help requested` + çıkış 1 idi). `salter list extra` reddediliyor.
- Hiç profil yokken `profil "x" yok (var olanlar: )` → `hiç profil tanımlı değil (örnek için: salter config init)`.
- Config artık **bilinmeyen anahtarları reddediyor** (`KnownFields`): `profils`/`strat` gibi yazım hataları sessizce profilsiz kalmaya yol açıyordu. YAML hataları Türkçe (`satır 1: bilinmeyen anahtar "profils"`, `"3x" geçersiz, beklenen: süre (ör. 3s, 5m)`). Boş / yalnızca yorum içeren dosya = varsayılanlar.
- runner: zaman aşımı / iptal / komut bulunamadı mesajları Türkçe (`CmdError`, `errors.Is` korunuyor).
- Yardım metni toparlandı; config/state yollarında XDG değişkenleri belirtildi.
- `go vet` + `staticcheck` (all) temiz: testlerde hiç kullanılmayan iki atama doğrulamaya çevrildi, doc yorumları ve bir receiver düzeltildi. Ölü kod (U1000) bulunmadı. golangci-lint Go 1.26 ile derlenmiş, 1.27 modülünü okuyamıyor (güncellenmedi).
- Yeni testler: CLI kullanım hataları (13 durum, çıkış 2, İngilizce sızıntı yok), yardım (8 durum, çıkış 0), config sıkı okuma, runner hata mesajları. CLI testleri geçici `XDG_*` ile izole.
- Bilerek yapılmayanlar → F7'de yapıldı.

## F7 — Ekler ✅

F6'da ertelenen üç iş.

- [x] Tek tek start/stop (TUI `space`, CLI `salter start|stop`) da state'e kaydedilir → restore "salter dokunmadan önceki hal" sözünü tam tutar
- [x] TUI'de `R`: restore önizleme → onay → uygula (CLI ile aynı `ApplyRestore`, arşiv dahil)
- [x] Başlatma sonrası ağ uyarısı: tüm arayüzlerde dinleme ve port çakışması (`lsof`, salt okunur)

**F7 notları (2026-12-10)**
- Ortak yol: `profile.Recorder.Note` + `profile.LoadRecorder`. Profil, CLI ve TUI aynı kodu kullanır. State **işlemden önce** okunur: bozuksa komut çalışmaz ("state.json okunamadı, işlem yapılmadı"). İşlem başarılı olup state yazılamazsa açıkça "restore bunu geri alamaz" denir.
- Kayıt yalnızca `start`/`stop` (`profile.Tracked`). `disable`/`enable` kaydedilmez: bilinçli kalıcı değişiklik, ayrıca restore'un start/stop mantığıyla geri alınamaz (disabled ajan bootstrap edilemez). Elle yapılanlarda `profile` alanı boş.
- TUI restore profil önizleme ekranını kullanır. Kayıtların hepsi zaten eski halindeyse komut çalıştırmadan "kayıtları temizle" seçeneği sunulur. Dry-run'da state ve arşiv değişmez (tmux'ta md5 ile doğrulandı).
- `internal/netcheck`: `lsof -nP -iTCP -sTCP:LISTEN -Fpcn` (~30 ms) ayrıştırılır; IPv4/IPv6 tekrarları birleştirilir. Uyarılar: `*`/`0.0.0.0`/`[::]` → "yerel ağdan erişilebilir"; aynı portta başka pid → "port N başka süreçte de açık: … ". Gerçek `lsof` çıktısı testdata'da (kişisel bilgi yok). Gerçek sistemde salt okunur denendi: caddy için `*:443, *:80` uyarısı.
- Kontrol başlatmadan ~1 sn sonra: CLI'da yeniden okuma sonrası (start, profile apply, restore), TUI'de pid görünen ilk yenilemede (en çok 3 deneme). Geç açılan portlar kaçabilir; uyarı engellemez. Durdurmalarda kontrol yok.
- Testler: netcheck (gerçek çıktı, mailpit senaryosu, bozuk girdi, lsof boş çıkış), TUI (space kaydı → R → geri alma + arşiv, vazgeç, zaten eski halinde → temizleme, bozuk state space'i engeller, disable ve dry-run kaydedilmez, port uyarısı akışı).
- **Gerçek test (2026-12-11, onaylı, betikle doğrulamalı, geçici `XDG_*`):** `salter start brew:mailpit --yes` → çalıştı, `önceki durum (stopped) kaydedildi`, state'te tek kayıt (`before: stopped`, profil boş). Uyarılar beklendiği gibi: `tüm ağ arayüzlerinde dinliyor (*:1025, *:8025)` ve 1025/8025 için `başka süreçte de açık: OrbStack Helper` (`dev-mailpit-1` container'ı). `salter restore --yes` → mailpit durdu, plist yok, süreç yok, state.json silindi, arşiv alındı. İki mailpit container'ı etkilenmedi (healthy). Portlar ~4 sn LAN'a açık kaldı.

## F8 — Sertleştirme + macOS Menü Çubuğu v1 ✅

- [x] `Makefile`, `state.json` `flock` kilidi, aynı saniye arşiv koruması (`O_EXCL`), TUI biriken port uyarıları, `TERM_PROGRAM`/`LC_TERMINAL` öz-koruma, brew plist silinme uyarısı
- [x] Faz A: ortak `ApplyRestore` kilit altında kayıt eşleşmesi, profil çözülen `Item.ID` tekilleştirme/çelişki engeli, `apps` hatasında güvenli `RestorePreview`, `config init --dry-run`
- [x] Faz B: `salter list --json --source <ad> --sample <süre>` + `confirm` alanı, `salter start|stop|disable|enable --json`
- [x] Faz C–D: `macos/` altında SwiftUI `MenuBarExtra` (`.window`, `LSUIElement`, ~375 px Türkçe panel, gerçek ikonlar, RAM/CPU sıralama, satır içi onay, sahte JSON testleri) ve `dist/Salter.app` paketleme (`macos/Scripts/bundle.sh`)

---

## Kararlar

- ✅ Go module yolu: `github.com/slymanmrcan/salter`
- ✅ Git: F1 başında `git init`; her faz sonunda kullanıcı onayıyla commit. Push yok.
- ✅ `/Library/LaunchAgents` (3. parti, root'a ait): **sadece göster, kilitli**. Açılıp kapatılabilen launchd öğeleri yalnızca `~/Library/LaunchAgents`.
- ✅ F3 gerçek testleri **geniş kapsamlı**: tek bir hedef yerine her provider için ayrı test (aşağıdaki test matrisi). Her gerçek aksiyondan önce hedef tek tek sorulur.

## F3/F5 test matrisi

Hedefler F0'a göre **aday**; her gerçek testten önce tekrar sorulacak.

| Provider | Aksiyon | Hedef (aday) | Dry-run | Gerçek | Geri döndü mü |
|---|---|---|---|---|---|
| brew | start → stop | `mailpit` (şu an kapalı, lokal mail yakalayıcı) | ✅ | ✅ 2026-12-10 | ✅ |
| brew | stop → start | `caddy` (çalışıyor; kısa kesinti olur) — opsiyonel | ✅ | atlandı (kullanıcı kararı) | — |
| OrbStack | stop → start | orbstack — **16 container çalışıyor, hepsi durur** | ✅ | atlandı (kullanıcı kararı) | — |
| launchd (~/Library) | bootout → bootstrap | `com.example.englishdaily` (RunAtLoad=false, zamanlanmış iş) | ✅ | ✅ 2026-12-10 | ✅ |
| launchd (~/Library) | disable → enable | `com.example.englishdaily` | ✅ | ✅ 2026-12-10 | ✅ |
| app | graceful quit | Itsycal | ✅ | ✅ 2026-12-10 | ✅ (`open -b` ile) |
| kilitli öğe | stop denemesi | `com.apple.Finder` | ✅ | ✅ reddedildi (dry-run'da da) | — |
| /Library agent | stop denemesi | `com.rogueamoeba.arkaudiod` | ✅ | ✅ reddedildi | — |
| Claude | stop denemesi | `apps:com.anthropic.claudefordesktop` | ✅ | ✅ reddedildi | — |
| profil | apply → restore | `f5test` (englishdaily + Itsycal + mailpit) | ✅ | ✅ 2026-12-10 | ✅ |
| tekil + ağ uyarısı | start → restore | `brew:mailpit` (uyarılar: LAN + OrbStack port çakışması) | ✅ | ✅ 2026-12-11 | ✅ |

## Keşif notları

Ham örnekler: `testdata/macos27/` (kullanıcı adı `testuser`, kişisel önekler `com.example.*` olarak maskeli). Tüm komutlar salt okunur çalıştırıldı, sudo kullanılmadı.

### launchd
- **`launchctl list`**: TSV, başlık `PID\tStatus\tLabel`. PID `-` = çalışmıyor. Status = son çıkış kodu, negatifse sinyal (`-9`). 569 satır, çoğu `com.apple.*`.
  - `application.<bundleid>.<sayı>.<sayı>` satırları = **çalışan GUI uygulamaları** (ör. `application.dev.kdrag0n.MacVirt...` = OrbStack). launchd provider'ı bunları atlamalı; app provider'ın işi.
- **`launchctl print gui/501`**: girintili blok formatı (`anahtar = değer`, `{ }` blokları). İşimize yarayan bölümler:
  - `services = { PID  durum  label }` — durum sütunu `-`, `(pe)` veya sayı olabiliyor.
  - `disabled services = { "label" => enabled|disabled }` — **kalıcı disable durumunu buradan okuyacağız.**
  - `unmanaged processes`, `endpoints` vb. büyük bölümler atlanacak.
- **`launchctl print gui/501/<label>`**: `state = running|not running`, `path`, `program`, `last exit code`, `runs`, `job state`. Bulunamazsa stderr'e `Could not find service ...`, **exit 113**.
- Plist'ler: hepsi XML (binary yok), ama **`com.google.keystone.agent.plist` boş dict, Label yok** → Label yoksa dosya adından türet / atla. `Program` olmadan sadece `ProgramArguments` olabiliyor, ya da tam tersi.
- `~/Library/LaunchAgents`: 9 plist (2'si `sh.brew.*`). `/Library/LaunchAgents`: 1 (`com.rogueamoeba.arkaudiod`, root). `/Library/LaunchDaemons` sistem domain'i → kapsam dışı (sadece bilgi).

### brew services
- `brew services list --json` → `[{name, status, user, file, exit_code}]`, ~0.75sn. `status`: `started`, `none` (başka değerler de olabilir: `stopped`, `error`, `scheduled` → toleranslı).
- `brew services info --all --json` → ek olarak `pid`, `running`, `loaded`, `service_name` veriyor, aynı hızda. **Bunu kullanalım.**
- **Çakışma:** brew servisleri aynı zamanda `sh.brew.<ad>` launchd ajanı. launchd provider'ı `sh.brew.*` label'larını göstermemeli (brew provider sahibi).

### OrbStack
- `orbctl version` → `Version: 2.2.5 (...)`. `orbctl status` → tek kelime; **exit kodu durumu veriyor**: Running=0, Stopped=1, Starting=2.
- `orbctl stop` argümansız = tüm OrbStack + Docker durur. `-f` **asla** kullanılmayacak (veri kaybı uyarısı var). `orbctl start` argümansız = önceki durumu geri getirir.
- Şu an 16 docker container çalışıyor, Linux makinesi yok.

### Login items / BTM (`sfltool dumpbtm`)
- macOS 27.2'de **sudo'suz çalışıyor** (exit 0, ~1160 satır). Eski sürümlerde root isteyebilir → hata olursa provider "kullanılamıyor" durumuna düşsün.
- `Records for UID <n>` bölümleri (-2, 0, 501); her öğe `#N:` + `Alan: değer` satırları. Alanlar: UUID, Name, Developer Name, Team Identifier, Type, Flags, Disposition, Identifier, URL, Executable Path, Bundle Identifier, Parent Identifier, Embedded Item Identifiers, Last Use, Generation. `(null)` değerleri var.
- `Type`: app, legacy agent, legacy daemon, login item, agent, daemon, developer, background tasks, dock tile, quicklook, spotlight.
- `Disposition: [enabled|disabled, allowed|disallowed, notified|not notified, alerted?] (0xNN)` bazen sonda `(pending authorization)`.
- `Identifier` öneki tipi kodluyor: `8.` legacy agent, `2.` app, `16.` legacy daemon → launchd label'ı ile eşleştirmede kullanılabilir (ör. `8.sh.brew.ollama`; ollama `disallowed`, yani Login Items'ta kapatılmış).
- BTM öğelerini değiştirmenin root'suz, desteklenen bir yolu yok → **salt okunur provider**, diğer öğeleri zenginleştirmek için ("Ayarlar'da arka plan izni kapalı" bilgisi).

### Uygulamalar
- `lsappinfo list` (~0.03sn, izin istemiyor) → her uygulama için `bundleID`, `pid`, `type="Foreground|UIElement|BackgroundOnly"`. Şu an 3 Foreground, 44 UIElement (menü bar uygulamaları), 22 BackgroundOnly.
- `osascript ... System Events` **kullanılmayacak**: Otomasyon izni (TCC) penceresi açtırır. Listeleme `lsappinfo` + gopsutil, kapatma `osascript -e 'quit app id "<bundleID>"'` (sadece o uygulamaya Apple Event; ilk seferde izin sorabilir, F3'te doğrulanacak).

### F1 için tasarım sonuçları
- Plist okuma: `howett.net/plist` (saf Go, XML+binary) — exec gerektirmiyor.
- Item id: `launchd:<label>`, `brew:<ad>`, `orbstack`, `app:<bundleID>`, `btm:<Identifier>`.
- Dedupe: `sh.brew.*` → brew; `application.*` → app.

### Yan bulgu (salter'la ilgisi yok)
- `com.example.englishdaily` son çalışmada **exit 127** (komut bulunamadı) vermiş; script yolu ya da içindeki bir komut bozuk olabilir.
