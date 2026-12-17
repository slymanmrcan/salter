## Özet

<!-- Ne değişti ve neden? -->

## Güvenlik ve Test Kontrol Listesi

- [ ] Tüm dış komutlar `internal/runner` üzerinden geçiyor; testler `runner.Fake` kullanıyor.
- [ ] Korumalı/kilitli öğeler (`com.apple.*`, `sudo`, öz-koruma) `action.Executor` kapısından geçmeden çalıştırılmıyor.
- [ ] `make check` (Go vet, staticcheck, race testleri, Swift testleri) temiz geçti.
- [ ] Kişisel kullanıcı adı / makine bilgisi eklenmedi.
