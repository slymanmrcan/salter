import Foundation
import Testing
@testable import SalterCore

// MARK: - Sahte istemci (gerçek uygulama/komut asla çalıştırmaz)

final class FakeSalterClient: SalterClientProtocol, @unchecked Sendable {
    let isDryRun: Bool
    private let lock = NSLock()

    var listCalls: [String] = []
    var stopCalls: [String] = []
    var listHandler: @Sendable (String) async throws -> SalterSnapshot
    var stopHandler: @Sendable (String) async throws -> ActionResult

    init(
        isDryRun: Bool = false,
        listHandler: @escaping @Sendable (String) async throws -> SalterSnapshot,
        stopHandler: @escaping @Sendable (String) async throws -> ActionResult = { id in
            ActionResult(id: id, status: "stopped", recorded: true)
        }
    ) {
        self.isDryRun = isDryRun
        self.listHandler = listHandler
        self.stopHandler = stopHandler
    }

    func listApps(sample: String) async throws -> SalterSnapshot {
        lock.withLock { listCalls.append(sample) }
        return try await listHandler(sample)
    }

    func stopApp(id: String) async throws -> ActionResult {
        lock.withLock { stopCalls.append(id) }
        return try await stopHandler(id)
    }
}

// MARK: - Testler

struct SalterCoreTests {
    @Test("Go salter list --json çıktısı doğru çözümlenir")
    func decodeSnapshotJSON() throws {
        let json = """
        {
          "confirm": true,
          "system": { "cpu": 18.5, "mem_used": 17179869184, "mem_total": 34359738368 },
          "groups": [
            {
              "source": "apps",
              "available": true,
              "items": [
                {
                  "id": "apps:com.example.Heavy",
                  "name": "HeavyApp",
                  "source": "apps",
                  "state": "running",
                  "pid": 1234,
                  "cpu": 14.2,
                  "mem_bytes": 1610612736,
                  "label": "com.example.Heavy",
                  "path": "/Applications/HeavyApp.app"
                },
                {
                  "id": "apps:com.anthropic.claudefordesktop",
                  "name": "Claude",
                  "source": "apps",
                  "state": "running",
                  "pid": 5678,
                  "cpu": 2.1,
                  "mem_bytes": 419430400,
                  "lock": "Claude: kapatmak bu oturumu sonlandırır",
                  "note": "menü çubuğu / arka plan",
                  "label": "com.anthropic.claudefordesktop",
                  "path": "/Applications/Claude.app"
                }
              ]
            }
          ]
        }
        """

        let snap = try JSONDecoder().decode(SalterSnapshot.self, from: Data(json.utf8))
        #expect(snap.confirm == true)
        #expect(snap.groups.count == 1)
        #expect(snap.groups[0].items.count == 2)
        #expect(snap.groups[0].items[0].isLocked == false)
        #expect(snap.groups[0].items[1].isLocked == true)
        #expect(snap.groups[0].items[1].isMenuBarApp == true)
        #expect(SalterFormat.memory(snap.groups[0].items[0].memBytes) == "1.5 GB")
        #expect(SalterFormat.memory(snap.groups[0].items[1].memBytes) == "400 MB")
    }

    @Test("Varsayılan sıralama RAM azalan; başlığa tıklayınca CPU ve yön değişir")
    @MainActor
    func sortingByMemoryAndCPU() async {
        let a = ServiceItem(id: "apps:a", name: "Alpha", cpu: 45.0, memBytes: 200 * 1024 * 1024)
        let b = ServiceItem(id: "apps:b", name: "Beta", cpu: 5.0, memBytes: 900 * 1024 * 1024)
        let c = ServiceItem(id: "apps:c", name: "Gamma", cpu: 15.0, memBytes: 500 * 1024 * 1024)

        let client = FakeSalterClient { _ in
            SalterSnapshot(confirm: true, system: SystemMetrics(), groups: [
                ProviderGroup(source: "apps", available: true, items: [a, b, c]),
            ])
        }
        let vm = MenuBarViewModel(client: client)
        await vm.performTwoPhaseRefresh()

        // Varsayılan: RAM azalan (Beta 900 -> Gamma 500 -> Alpha 200)
        #expect(vm.sortColumn == .memory)
        #expect(vm.sortDirection == .descending)
        #expect(vm.sortedItems.map(\.name) == ["Beta", "Gamma", "Alpha"])

        // RAM başlığına tekrar tıklanınca artan
        vm.toggleSort(.memory)
        #expect(vm.sortDirection == .ascending)
        #expect(vm.sortedItems.map(\.name) == ["Alpha", "Gamma", "Beta"])

        // CPU başlığına tıklanınca CPU azalan (Alpha 45 -> Gamma 15 -> Beta 5)
        vm.toggleSort(.cpu)
        #expect(vm.sortColumn == .cpu)
        #expect(vm.sortDirection == .descending)
        #expect(vm.sortedItems.map(\.name) == ["Alpha", "Gamma", "Beta"])
    }

    @Test("İki aşamalı yenileme önce 0s sonra 700ms çağırır ve CPU işaretini günceller")
    @MainActor
    func twoPhaseRefresh() async {
        let client = FakeSalterClient { sample in
            let cpu = sample == "0s" ? 0.0 : 22.5
            return SalterSnapshot(confirm: true, system: SystemMetrics(), groups: [
                ProviderGroup(source: "apps", available: true, items: [
                    ServiceItem(id: "apps:x", name: "X", cpu: cpu, memBytes: 100 * 1024 * 1024),
                ]),
            ])
        }
        let vm = MenuBarViewModel(client: client)
        #expect(vm.cpuSampled == false)
        await vm.performTwoPhaseRefresh()

        #expect(client.listCalls == ["0s", "700ms"])
        #expect(vm.cpuSampled == true)
        #expect(vm.items.first?.cpu == 22.5)
    }

    @Test("confirm: true iken satır içi onay ister; kilitli öğe asla kapatılmaz")
    @MainActor
    func confirmPolicyAndLockedItem() async {
        let normal = ServiceItem(id: "apps:com.example.Notes", name: "Notes", memBytes: 128 * 1024 * 1024)
        let locked = ServiceItem(id: "apps:com.anthropic.claudefordesktop", name: "Claude", lock: "Claude korumalı")

        let client = FakeSalterClient(
            listHandler: { _ in
                SalterSnapshot(confirm: true, system: SystemMetrics(), groups: [
                    ProviderGroup(source: "apps", available: true, items: [normal, locked]),
                ])
            },
            stopHandler: { id in
                ActionResult(id: id, name: "Notes", status: "stopped", recorded: true)
            }
        )

        let vm = MenuBarViewModel(client: client)
        await vm.performTwoPhaseRefresh()

        // Kilitli öğede ne onay açılır ne stop çağrılır.
        vm.requestClose(locked)
        #expect(vm.confirmingID == nil)
        await vm.executeClose(locked)
        #expect(client.stopCalls.isEmpty)

        // Normal öğede confirm: true -> ilk tık sadece satır içi onayı açar.
        vm.requestClose(normal)
        #expect(vm.confirmingID == normal.id)
        #expect(client.stopCalls.isEmpty)

        // Vazgeçince sıfırlanır.
        vm.cancelClose()
        #expect(vm.confirmingID == nil)

        // Onaylayıp çalıştırınca stop çağrılır ve bilgi bandı çıkar.
        await vm.executeClose(normal)
        #expect(client.stopCalls == [normal.id])
        #expect(vm.banner?.kind == .info)
        #expect(vm.banner?.text.contains("kapatıldı") == true)
    }

    @Test("Kaydetme sorusu (still_running), Otomasyon izni hatası ve dry-run doğru gösterilir")
    @MainActor
    func stopOutcomesAndErrors() async {
        let app = ServiceItem(id: "apps:com.example.Editor", name: "Editor")

        // 1. still_running (kaydetme diyaloğu açık)
        let stillClient = FakeSalterClient(
            listHandler: { _ in SalterSnapshot(system: SystemMetrics(), groups: [ProviderGroup(source: "apps", available: true, items: [app])]) },
            stopHandler: { id in ActionResult(id: id, name: "Editor", status: "still_running", nowState: "running") }
        )
        let vm1 = MenuBarViewModel(client: stillClient)
        await vm1.executeClose(app)
        #expect(vm1.banner?.kind == .warning)
        #expect(vm1.banner?.text.contains("kaydetme sorusu") == true)

        // 2. macOS Otomasyon (TCC -1743) izni hatası
        let tccClient = FakeSalterClient(
            listHandler: { _ in SalterSnapshot(system: SystemMetrics(), groups: [ProviderGroup(source: "apps", available: true, items: [app])]) },
            stopHandler: { id in
                ActionResult(id: id, name: "Editor", status: "error", error: "osascript: çıkış 1: Not authorized to send Apple events to Editor. (-1743)")
            }
        )
        let vm2 = MenuBarViewModel(client: tccClient)
        await vm2.executeClose(app)
        #expect(vm2.banner?.kind == .error)
        #expect(vm2.banner?.text.contains("Otomasyon izni") == true)

        // 3. dry-run
        let dryClient = FakeSalterClient(
            isDryRun: true,
            listHandler: { _ in SalterSnapshot(system: SystemMetrics(), groups: [ProviderGroup(source: "apps", available: true, items: [app])]) },
            stopHandler: { id in
                ActionResult(id: id, name: "Editor", dryRun: true, status: "dry_run", commands: [#"osascript -e quit app id "com.example.Editor""#])
            }
        )
        let vm3 = MenuBarViewModel(client: dryClient)
        await vm3.executeClose(app)
        #expect(vm3.banner?.kind == .info)
        #expect(vm3.banner?.text.contains("[dry-run]") == true)
    }

    @Test("Listeleme hatasında hata durumu gösterilir")
    @MainActor
    func listErrorIsSurfaced() async {
        let client = FakeSalterClient { _ in
            SalterSnapshot(system: SystemMetrics(), groups: [
                ProviderGroup(source: "apps", available: true, items: [], error: "lsappinfo çıkış 1"),
            ])
        }
        let vm = MenuBarViewModel(client: client)
        await vm.performTwoPhaseRefresh()
        #expect(vm.listError?.contains("lsappinfo çıkış 1") == true)
        // Hata olunca ikinci (700ms) aşamaya geçilmemeli.
        #expect(client.listCalls == ["0s"])
    }

    @Test("ProcessSalterClient Foundation.Process ile sahte ikiliden JSON okur")
    func processClientReadsFakeBinaryJSON() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("salter-proc-test-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }

        let script = dir.appendingPathComponent("fake-salter")
        let body = """
        #!/bin/sh
        if [ "$1" = "list" ]; then
          cat <<'EOF'
        {"confirm":true,"system":{"cpu":5.0,"mem_used":1024,"mem_total":2048},"groups":[{"source":"apps","available":true,"items":[{"id":"apps:com.example.Demo","name":"Demo","source":"apps","state":"running","pid":99,"cpu":3.5,"mem_bytes":104857600,"label":"com.example.Demo","path":"/Applications/Demo.app"}]}]}
        EOF
          exit 0
        fi
        if [ "$1" = "stop" ]; then
          cat <<'EOF'
        {"id":"apps:com.example.Demo","name":"Demo","action":"stop","dry_run":true,"status":"dry_run","commands":["osascript -e quit app id \\"com.example.Demo\\""]}
        EOF
          exit 0
        fi
        exit 1
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)

        let located = SalterBinaryLocator.locate(environment: ["SALTER_BIN": script.path])
        #expect(located == script)

        let client = ProcessSalterClient(binaryURL: located, isDryRun: true)
        let snap = try await client.listApps(sample: "0s")
        #expect(snap.groups.first?.items.first?.name == "Demo")

        let stop = try await client.stopApp(id: "apps:com.example.Demo")
        #expect(stop.status == "dry_run")
        #expect(stop.dryRun == true)
    }
}
