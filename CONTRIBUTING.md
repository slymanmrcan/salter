# Contributing to Salter

Katkılarınızı bekleriz! Salter gerçek macOS servislerini ve uygulamalarını yönettiği için güvenlik ve test kurallarını sıkı tutuyoruz.

## Geliştirme Ortamı

- macOS 14+ (Apple Silicon önerilir)
- Go 1.27+
- Xcode / Command Line Tools (Swift 6 — `macos/` menü çubuğu için)
- İsteğe bağlı araçlar: `staticcheck`, `govulncheck`, `golangci-lint`

## Temel Komutlar

```bash
make check          # gofmt, go vet, staticcheck, go test (-race), swift test
make vuln           # govulncheck ile güvenlik açığı taraması
make build          # ./salter CLI/TUI derle
make macos-build    # dist/Salter.app oluştur
make macos-dry      # Salter.app'i güvenli --dry-run modunda dene
```

## Mimari & Güvenlik Kuralları

1. **Tüm dış komutlar `internal/runner` üzerinden geçer.** Unit testlerde her zaman `runner.Fake` kullanılır; testler asla gerçek macOS servislerini veya uygulamalarını başlatmaz/durdurmaz.
2. **Tek mutasyon kapısı (`internal/action.Executor`):** Provider'lar yalnızca saf `Plan` üretir. Kilitli, korumalı (`com.apple.*`), `sudo` gerektiren veya öz-korumalı öğeler için komut üretilmez.
3. **Kişisel veri yok:** `testdata/` örnekleri kullanıcı adı ve özel servis adlarından arındırılmış olmalıdır (`testuser`, `com.example.*`).
4. **Küçük ve odaklanmış PR'lar:** Her davranış değişikliği için izole birim testi ekleyin.

## PR Göndermeden Önce

- `make check` temiz geçmeli.
- `make vuln` yeni bilinen zafiyet bildirmemeli.
- Yeni CLI bayrakları veya TUI kısayolları `README.md` içinde belgelenmeli.
