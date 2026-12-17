BINARY := salter
CMD := ./cmd/salter

.DEFAULT_GOAL := help

.PHONY: help build install fmt fmt-check test test-v test-race vet lint vuln check list list-all run-dry macos-test macos-build macos-dry clean

help: ## Kullanılabilir hedefleri listele
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Binary'yi kök dizine derle (./salter)
	go build -o $(BINARY) $(CMD)

install: ## Binary'yi GOPATH/bin altına kur
	go install $(CMD)

fmt: ## Tüm Go dosyalarını gofmt ile biçimlendir
	gofmt -w .

fmt-check: ## Biçimlendirilmemiş Go dosyası var mı kontrol et
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Biçimlendirilmemiş dosyalar:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

test: ## Tüm birim testlerini çalıştır (FakeRunner ile, sisteme dokunmaz)
	go test ./...

test-v: ## Birim testlerini ayrıntılı çalıştır
	go test -v ./...

test-race: ## Birim testlerini race detector ile çalıştır
	go test -race -count=1 ./...

vet: ## go vet ile statik kontrol yap
	go vet ./...

lint: fmt-check vet ## gofmt + go vet + staticcheck çalıştır
	@if command -v staticcheck >/dev/null 2>&1; then \
		staticcheck ./...; \
	else \
		echo "staticcheck bulunamadı (atlandı)"; \
	fi

vuln: ## govulncheck ile Go bağımlılık/stdlib güvenlik taraması yap
	@if command -v govulncheck >/dev/null 2>&1; then \
		govulncheck ./...; \
	else \
		echo "govulncheck kurulu değil: go install golang.org/x/vuln/cmd/govulncheck@latest"; \
		exit 1; \
	fi

check: lint test macos-test ## Tüm Go ve Swift kontrollerini + testlerini çalıştır

list: build ## Salt okunur servis listesini göster (salter list)
	./$(BINARY) list

list-all: build ## Korumalı öğeler dahil salt okunur liste (salter list --all)
	./$(BINARY) list --all

run-dry: build ## TUI'yi güvenli --dry-run modunda aç (hiçbir komut çalışmaz)
	./$(BINARY) --dry-run

macos-test: ## macOS SwiftUI çekirdek testlerini çalıştır (sahte veriyle)
	swift test --package-path macos

macos-build: ## Güncel Go çekirdeği gömülü dist/Salter.app paketini oluştur
	bash macos/Scripts/bundle.sh

macos-dry: macos-build ## Salter.app menü çubuğunu güvenli --dry-run modunda başlat
	SALTER_DRY_RUN=1 dist/Salter.app/Contents/MacOS/SalterMenuBar --dry-run

clean: ## Derlenen binary, dist/Salter.app ve Swift build önbelleğini temizle
	rm -rf $(BINARY) dist macos/.build
