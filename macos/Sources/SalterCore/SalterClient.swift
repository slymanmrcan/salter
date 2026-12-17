import Foundation

/// Go `salter` CLI ile konuşan soyut istemci. Testlerde sahte istemci verilir.
public protocol SalterClientProtocol: Sendable {
    var isDryRun: Bool { get }
    func listApps(sample: String) async throws -> SalterSnapshot
    func stopApp(id: String) async throws -> ActionResult
}

public enum SalterClientError: LocalizedError, Sendable, Equatable {
    case binaryNotFound(String)
    case processFailed(code: Int32, stderr: String)
    case invalidJSON(String)

    public var errorDescription: String? {
        switch self {
        case .binaryNotFound(let hint):
            return "Salter çekirdek ikilisi bulunamadı (\(hint))"
        case .processFailed(_, let stderr):
            let msg = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            return msg.isEmpty ? "Salter komutu başarısız oldu" : msg
        case .invalidJSON(let detail):
            return "Salter çıktısı çözülemedi: \(detail)"
        }
    }
}

/// Paketteki güncel Go çalıştırılabilir dosyasını bulur.
/// Kök dizindeki eski derlemelere güvenmez; öncelik sırası:
/// 1. `SALTER_BIN` ortam değişkeni (geliştirme/test için açık override)
/// 2. `.app` paketi içi (`Contents/Resources/salter` veya `Contents/Helpers/salter`)
public enum SalterBinaryLocator {
    public static func locate(
        bundle: Bundle = .main,
        environment: [String: String] = ProcessInfo.processInfo.environment,
        fileManager: FileManager = .default
    ) -> URL? {
        if let override = environment["SALTER_BIN"], !override.isEmpty {
            let url = URL(fileURLWithPath: override)
            if fileManager.isExecutableFile(atPath: url.path) {
                return url
            }
        }
        let candidates: [URL?] = [
            bundle.resourceURL?.appendingPathComponent("salter"),
            bundle.bundleURL.appendingPathComponent("Contents/Helpers/salter"),
        ]
        for case let url? in candidates where fileManager.isExecutableFile(atPath: url.path) {
            return url
        }
        return nil
    }
}

/// Go `salter` ikilisini Foundation `Process` ile arka planda çalıştırır.
public final class ProcessSalterClient: SalterClientProtocol, @unchecked Sendable {
    public let binaryURL: URL?
    public let isDryRun: Bool

    public init(binaryURL: URL? = SalterBinaryLocator.locate(), isDryRun: Bool = false) {
        self.binaryURL = binaryURL
        self.isDryRun = isDryRun
    }

    public func listApps(sample: String) async throws -> SalterSnapshot {
        let args = ["list", "--json", "--source", "apps", "--sample", sample]
        let out = try await run(args: args)
        if out.exitCode != 0 {
            throw SalterClientError.processFailed(code: out.exitCode, stderr: out.stderrText)
        }
        do {
            return try JSONDecoder().decode(SalterSnapshot.self, from: out.stdout)
        } catch {
            throw SalterClientError.invalidJSON(error.localizedDescription)
        }
    }

    public func stopApp(id: String) async throws -> ActionResult {
        var args = ["stop", id, "--yes", "--json"]
        if isDryRun {
            args.append("--dry-run")
        }
        let out = try await run(args: args)
        // Hata durumunda da Go stdout'a yapısal ActionResult yazar; önce onu çözmeyi dene.
        if !out.stdout.isEmpty, let decoded = try? JSONDecoder().decode(ActionResult.self, from: out.stdout) {
            return decoded
        }
        if out.exitCode != 0 {
            throw SalterClientError.processFailed(code: out.exitCode, stderr: out.stderrText)
        }
        throw SalterClientError.invalidJSON("boş yanıt")
    }

    private struct ProcessOutput: Sendable {
        let stdout: Data
        let stderr: Data
        let exitCode: Int32

        var stderrText: String {
            String(data: stderr, encoding: .utf8) ?? ""
        }
    }

    private func run(args: [String]) async throws -> ProcessOutput {
        guard let binaryURL else {
            throw SalterClientError.binaryNotFound("pakette 'salter' yok; SALTER_BIN ile yol verilebilir")
        }

        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                let process = Process()
                process.executableURL = binaryURL
                process.arguments = args

                let outPipe = Pipe()
                let errPipe = Pipe()
                process.standardOutput = outPipe
                process.standardError = errPipe

                // Büyük çıktılarda pipe tamponu dolup kilitlenmesin diye arka planda oku.
                let group = DispatchGroup()
                final class Box: @unchecked Sendable {
                    var data = Data()
                }
                let outBox = Box()
                let errBox = Box()

                group.enter()
                DispatchQueue.global(qos: .userInitiated).async {
                    outBox.data = outPipe.fileHandleForReading.readDataToEndOfFile()
                    group.leave()
                }
                group.enter()
                DispatchQueue.global(qos: .userInitiated).async {
                    errBox.data = errPipe.fileHandleForReading.readDataToEndOfFile()
                    group.leave()
                }

                process.terminationHandler = { proc in
                    group.notify(queue: .global(qos: .userInitiated)) {
                        continuation.resume(returning: ProcessOutput(
                            stdout: outBox.data,
                            stderr: errBox.data,
                            exitCode: proc.terminationStatus
                        ))
                    }
                }

                do {
                    try process.run()
                } catch {
                    continuation.resume(throwing: error)
                }
            }
        } onCancel: {
            // İptal üst Task üzerinden işlenir; kısa ömürlü CLI çağrısı kendini bitirir.
        }
    }
}
