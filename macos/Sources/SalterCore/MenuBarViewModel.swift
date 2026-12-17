import Foundation
import Observation

public struct BannerMessage: Sendable, Equatable {
    public enum Kind: Sendable, Equatable {
        case info
        case warning
        case error
    }

    public let kind: Kind
    public let text: String

    public init(kind: Kind, text: String) {
        self.kind = kind
        self.text = text
    }
}

/// Menü çubuğu panelinin durum yöneticisi.
/// - Panel kapalıyken sıfır tarama yapar (`panelClosed()` açık görevleri iptal eder).
/// - Açılışta iki aşamalı yeniler: önce `0s` ile anında liste + RAM, ardından `700ms` ile gerçek CPU%.
/// - `confirm == true` iken satır içi ikinci tık onayı ister; `confirm == false` iken doğrudan kapatır.
@MainActor
@Observable
public final class MenuBarViewModel {
    public private(set) var items: [ServiceItem] = []
    public private(set) var system: SystemMetrics = SystemMetrics()
    public private(set) var confirmRequired: Bool = true
    public private(set) var isLoading: Bool = false
    public private(set) var cpuSampled: Bool = false
    public private(set) var listError: String?
    public private(set) var banner: BannerMessage?

    public private(set) var sortColumn: SortColumn = .memory
    public private(set) var sortDirection: SortDirection = .descending

    /// Satır içi onay bekleyen öğe id'si (`confirmRequired == true` iken).
    public private(set) var confirmingID: String?
    /// Şu an kapatma komutu çalışan öğe id'si.
    public private(set) var stoppingID: String?

    public let isDryRun: Bool

    private let client: SalterClientProtocol
    private var refreshTask: Task<Void, Never>?

    public init(client: SalterClientProtocol) {
        self.client = client
        self.isDryRun = client.isDryRun
    }

    public var sortedItems: [ServiceItem] {
        SalterFormat.sort(items, by: sortColumn, direction: sortDirection)
    }

    public var appCount: Int {
        items.count
    }

    public func toggleSort(_ column: SortColumn) {
        if sortColumn == column {
            sortDirection.toggle()
        } else {
            sortColumn = column
            sortDirection = .descending
        }
    }

    public func dismissBanner() {
        banner = nil
    }

    /// Panel açıldığında çağrılır: anlık liste + arka planda CPU örneklemesi başlatır.
    public func panelOpened() {
        confirmingID = nil
        startRefresh()
    }

    /// Panel kapandığında çağrılır: tüm yenileme görevlerini iptal eder (kapalıyken sıfır tarama).
    public func panelClosed() {
        refreshTask?.cancel()
        refreshTask = nil
        isLoading = false
        confirmingID = nil
    }

    /// Manuel yenile düğmesi.
    public func refreshNow() {
        confirmingID = nil
        startRefresh()
    }

    /// Testlerde doğrudan beklenebilir iki aşamalı yenileme.
    public func performTwoPhaseRefresh() async {
        isLoading = true
        listError = nil

        // Aşama 1: 0s ile anında liste + RAM
        let instantOK = await loadOnce(sample: "0s", marksCPUSampled: false)
        if !instantOK || Task.isCancelled {
            isLoading = false
            return
        }

        // Aşama 2: 700ms ile gerçek CPU%
        _ = await loadOnce(sample: "700ms", marksCPUSampled: true)
        isLoading = false
    }

    /// Satırdaki "Kapat" düğmesine basıldığında çağrılır.
    public func requestClose(_ item: ServiceItem) {
        guard !item.isLocked, stoppingID == nil else { return }
        if confirmRequired {
            confirmingID = item.id
        } else {
            Task { await executeClose(item) }
        }
    }

    public func cancelClose() {
        confirmingID = nil
    }

    /// Satır içi onaydaki "Onayla" düğmesine basıldığında çağrılır.
    public func confirmClose(_ item: ServiceItem) {
        guard !item.isLocked, stoppingID == nil else { return }
        confirmingID = nil
        Task { await executeClose(item) }
    }

    /// Kapatma komutunu Go tek kapısından çalıştırır ve sonucu doğrular.
    public func executeClose(_ item: ServiceItem) async {
        guard !item.isLocked else { return }
        confirmingID = nil
        stoppingID = item.id
        banner = nil
        defer { stoppingID = nil }

        do {
            let res = try await client.stopApp(id: item.id)
            applyStopResult(res, item: item)
            if res.status == "stopped" || res.status == "changed" {
                await performTwoPhaseRefresh()
            }
        } catch {
            banner = BannerMessage(kind: .error, text: humanizeError(error.localizedDescription, appName: item.name))
        }
    }

    // MARK: - İç yardımcılar

    private func startRefresh() {
        refreshTask?.cancel()
        refreshTask = Task { [weak self] in
            await self?.performTwoPhaseRefresh()
        }
    }

    private func loadOnce(sample: String, marksCPUSampled: Bool) async -> Bool {
        do {
            let snap = try await client.listApps(sample: sample)
            if Task.isCancelled { return false }
            confirmRequired = snap.confirm
            system = snap.system
            guard let appsGroup = snap.groups.first(where: { $0.source == "apps" }) else {
                listError = "Uygulama listesi yanıtta bulunamadı."
                return false
            }
            if let err = appsGroup.error, !err.isEmpty {
                listError = "Uygulamalar okunamadı: \(err)"
                return false
            }
            if !appsGroup.available {
                listError = "Uygulama kaynağı (lsappinfo) kullanılamıyor."
                return false
            }
            items = appsGroup.items
            if marksCPUSampled {
                cpuSampled = true
            }
            listError = nil
            return true
        } catch {
            if Task.isCancelled { return false }
            listError = error.localizedDescription
            return false
        }
    }

    private func applyStopResult(_ res: ActionResult, item: ServiceItem) {
        let name = res.name ?? item.name
        switch res.status {
        case "stopped", "changed":
            banner = BannerMessage(kind: .info, text: "\(name) kapatıldı.")
        case "still_running":
            banner = BannerMessage(
                kind: .warning,
                text: "\(name) hâlâ açık — kaydetme sorusu veya onay penceresi bekliyor olabilir."
            )
        case "unverified":
            let detail = res.error.map { " (\($0))" } ?? ""
            banner = BannerMessage(
                kind: .warning,
                text: "\(name) için kapatma gönderildi ama yeni durum doğrulanamadı\(detail)."
            )
        case "dry_run":
            let cmd = res.commands.joined(separator: " && ")
            banner = BannerMessage(kind: .info, text: "[dry-run] \(name) kapatılmadı: \(cmd)")
        default:
            let raw = res.error ?? "Bilinmeyen hata"
            banner = BannerMessage(kind: .error, text: humanizeError(raw, appName: name))
        }
    }

    private func humanizeError(_ raw: String, appName: String) -> String {
        let lower = raw.lowercased()
        if lower.contains("-1743") || lower.contains("not authorized") || lower.contains("apple events") {
            return "\(appName) kapatılamadı: macOS Otomasyon izni gerekli (Sistem Ayarları › Gizlilik ve Güvenlik › Otomasyon)."
        }
        if lower.contains("zaman aşımı") || lower.contains("timeout") {
            return "\(appName) kapatma zaman aşımına uğradı — kaydetme sorusu bekliyor olabilir."
        }
        return "\(appName): \(raw)"
    }
}
