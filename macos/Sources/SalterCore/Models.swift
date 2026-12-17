import Foundation

// MARK: - Go CLI JSON şeması (salter list --json)

public struct SalterSnapshot: Codable, Sendable, Equatable {
    public let confirm: Bool
    public let system: SystemMetrics
    public let groups: [ProviderGroup]

    public init(confirm: Bool = true, system: SystemMetrics, groups: [ProviderGroup]) {
        self.confirm = confirm
        self.system = system
        self.groups = groups
    }

    enum CodingKeys: String, CodingKey {
        case confirm, system, groups
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.confirm = try c.decodeIfPresent(Bool.self, forKey: .confirm) ?? true
        self.system = try c.decode(SystemMetrics.self, forKey: .system)
        self.groups = try c.decodeIfPresent([ProviderGroup].self, forKey: .groups) ?? []
    }
}

public struct SystemMetrics: Codable, Sendable, Equatable {
    public let cpu: Double
    public let memUsed: UInt64
    public let memTotal: UInt64

    public init(cpu: Double = 0, memUsed: UInt64 = 0, memTotal: UInt64 = 0) {
        self.cpu = cpu
        self.memUsed = memUsed
        self.memTotal = memTotal
    }

    enum CodingKeys: String, CodingKey {
        case cpu
        case memUsed = "mem_used"
        case memTotal = "mem_total"
    }
}

public struct ProviderGroup: Codable, Sendable, Equatable {
    public let source: String
    public let available: Bool
    public let items: [ServiceItem]
    public let error: String?

    public init(source: String, available: Bool, items: [ServiceItem] = [], error: String? = nil) {
        self.source = source
        self.available = available
        self.items = items
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case source, available, items, error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.source = try c.decode(String.self, forKey: .source)
        self.available = try c.decode(Bool.self, forKey: .available)
        self.items = try c.decodeIfPresent([ServiceItem].self, forKey: .items) ?? []
        self.error = try c.decodeIfPresent(String.self, forKey: .error)
    }
}

public struct ServiceItem: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let name: String
    public let source: String
    public let state: String
    public let pid: Int
    public let cpu: Double
    public let memBytes: UInt64
    public let protected: Bool
    public let lock: String
    public let needsSudo: Bool
    public let disabled: Bool
    public let note: String
    public let label: String
    public let path: String

    public init(
        id: String,
        name: String,
        source: String = "apps",
        state: String = "running",
        pid: Int = 0,
        cpu: Double = 0,
        memBytes: UInt64 = 0,
        protected: Bool = false,
        lock: String = "",
        needsSudo: Bool = false,
        disabled: Bool = false,
        note: String = "",
        label: String = "",
        path: String = ""
    ) {
        self.id = id
        self.name = name
        self.source = source
        self.state = state
        self.pid = pid
        self.cpu = cpu
        self.memBytes = memBytes
        self.protected = protected
        self.lock = lock
        self.needsSudo = needsSudo
        self.disabled = disabled
        self.note = note
        self.label = label
        self.path = path
    }

    enum CodingKeys: String, CodingKey {
        case id, name, source, state, pid, cpu
        case memBytes = "mem_bytes"
        case protected, lock
        case needsSudo = "needs_sudo"
        case disabled, note, label, path
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.id = try c.decode(String.self, forKey: .id)
        self.name = try c.decode(String.self, forKey: .name)
        self.source = try c.decode(String.self, forKey: .source)
        self.state = try c.decode(String.self, forKey: .state)
        self.pid = try c.decodeIfPresent(Int.self, forKey: .pid) ?? 0
        self.cpu = try c.decodeIfPresent(Double.self, forKey: .cpu) ?? 0
        self.memBytes = try c.decodeIfPresent(UInt64.self, forKey: .memBytes) ?? 0
        self.protected = try c.decodeIfPresent(Bool.self, forKey: .protected) ?? false
        self.lock = try c.decodeIfPresent(String.self, forKey: .lock) ?? ""
        self.needsSudo = try c.decodeIfPresent(Bool.self, forKey: .needsSudo) ?? false
        self.disabled = try c.decodeIfPresent(Bool.self, forKey: .disabled) ?? false
        self.note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        self.label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        self.path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
    }

    /// Kilitli / korumalı öğelere dokunulmaz (Go Executor ile tutarlı görsel durum).
    public var isLocked: Bool {
        protected || needsSudo || !lock.isEmpty
    }

    public var lockReason: String {
        if protected { return "Korumalı sistem uygulaması" }
        if needsSudo { return "Root yetkisi gerekir (salter sudo çalıştırmaz)" }
        if !lock.isEmpty { return lock }
        return ""
    }

    public var isMenuBarApp: Bool {
        note.localizedCaseInsensitiveContains("menü")
    }
}

// MARK: - Go CLI JSON şeması (salter stop <id> --yes --json)

public struct ActionResult: Codable, Sendable, Equatable {
    public let id: String
    public let name: String?
    public let action: String
    public let dryRun: Bool
    public let status: String // "stopped", "still_running", "changed", "unverified", "dry_run", "error"
    public let nowState: String?
    public let commands: [String]
    public let warn: String?
    public let recorded: Bool
    public let ports: [String]
    public let error: String?

    public init(
        id: String,
        name: String? = nil,
        action: String = "stop",
        dryRun: Bool = false,
        status: String,
        nowState: String? = nil,
        commands: [String] = [],
        warn: String? = nil,
        recorded: Bool = false,
        ports: [String] = [],
        error: String? = nil
    ) {
        self.id = id
        self.name = name
        self.action = action
        self.dryRun = dryRun
        self.status = status
        self.nowState = nowState
        self.commands = commands
        self.warn = warn
        self.recorded = recorded
        self.ports = ports
        self.error = error
    }

    enum CodingKeys: String, CodingKey {
        case id, name, action
        case dryRun = "dry_run"
        case status
        case nowState = "now_state"
        case commands, warn, recorded, ports, error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        self.name = try c.decodeIfPresent(String.self, forKey: .name)
        self.action = try c.decodeIfPresent(String.self, forKey: .action) ?? "stop"
        self.dryRun = try c.decodeIfPresent(Bool.self, forKey: .dryRun) ?? false
        self.status = try c.decode(String.self, forKey: .status)
        self.nowState = try c.decodeIfPresent(String.self, forKey: .nowState)
        self.commands = try c.decodeIfPresent([String].self, forKey: .commands) ?? []
        self.warn = try c.decodeIfPresent(String.self, forKey: .warn)
        self.recorded = try c.decodeIfPresent(Bool.self, forKey: .recorded) ?? false
        self.ports = try c.decodeIfPresent([String].self, forKey: .ports) ?? []
        self.error = try c.decodeIfPresent(String.self, forKey: .error)
    }
}

// MARK: - Sıralama ve biçimlendirme

public enum SortColumn: String, Sendable, Equatable {
    case memory
    case cpu
}

public enum SortDirection: Sendable, Equatable {
    case descending
    case ascending

    public mutating func toggle() {
        self = (self == .descending) ? .ascending : .descending
    }
}

public enum SalterFormat {
    public static func memory(_ bytes: UInt64) -> String {
        if bytes == 0 { return "—" }
        let kb: Double = 1024
        let mb = kb * 1024
        let gb = mb * 1024
        let value = Double(bytes)
        if value >= gb {
            return String(format: "%.1f GB", value / gb)
        }
        if value >= mb {
            return String(format: "%.0f MB", value / mb)
        }
        if value >= kb {
            return String(format: "%.0f KB", value / kb)
        }
        return "\(bytes) B"
    }

    public static func cpu(_ percent: Double, sampled: Bool) -> String {
        if !sampled { return "…" }
        return String(format: "%.1f%%", percent)
    }

    public static func sort(_ items: [ServiceItem], by column: SortColumn, direction: SortDirection) -> [ServiceItem] {
        items.sorted { lhs, rhs in
            let primary: ComparisonResult
            switch column {
            case .memory:
                if lhs.memBytes != rhs.memBytes {
                    primary = lhs.memBytes < rhs.memBytes ? .orderedAscending : .orderedDescending
                } else if lhs.cpu != rhs.cpu {
                    primary = lhs.cpu < rhs.cpu ? .orderedAscending : .orderedDescending
                } else {
                    primary = .orderedSame
                }
            case .cpu:
                if lhs.cpu != rhs.cpu {
                    primary = lhs.cpu < rhs.cpu ? .orderedAscending : .orderedDescending
                } else if lhs.memBytes != rhs.memBytes {
                    primary = lhs.memBytes < rhs.memBytes ? .orderedAscending : .orderedDescending
                } else {
                    primary = .orderedSame
                }
            }
            if primary != .orderedSame {
                return direction == .descending ? (primary == .orderedDescending) : (primary == .orderedAscending)
            }
            return lhs.name.localizedCaseInsensitiveCompare(rhs.name) == .orderedAscending
        }
    }
}
