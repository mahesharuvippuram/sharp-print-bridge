import Foundation

public enum SetupStatus: Equatable {
    case ready, missing, broken, unreachable

    /// The exact copy shown in the app.
    public func message(host: String) -> String {
        switch self {
        case .ready: return "Ready to print"
        case .missing: return "The Sharp printer is not set up on this Mac."
        case .broken: return "The Sharp printer needs repairing."
        case .unreachable: return "Printer PC \(host) is off or not reachable"
        }
    }
}

public struct SetupError: Error, CustomStringConvertible {
    public let description: String
}

/// Checks and repairs the Mac's queue for the Sharp print bridge.
public struct PrinterSetup {
    let runner: CommandRunner
    let uri: String
    let queue: String
    let staleQueues: [String]

    public init(runner: CommandRunner,
                uri: String,
                queue: String = "Sharp_AR6020D",
                staleQueues: [String] = []) {
        self.runner = runner
        self.uri = uri
        self.queue = queue
        self.staleQueues = staleQueues
    }

    /// The print PC's name or address, from the bridge URI.
    public var host: String { URL(string: uri)?.host ?? uri }

    private var hostPort: (String, String) {
        (host, String(URL(string: uri)?.port ?? 631))
    }

    func reachable() -> Bool {
        let (h, p) = hostPort
        return runner.run("/usr/bin/nc", ["-z", "-G", "5", h, p]).status == 0
    }

    public func check() -> SetupStatus {
        guard reachable() else { return .unreachable }
        let v = runner.run("/usr/bin/lpstat", ["-v", queue])
        guard v.status == 0, !v.out.isEmpty else { return .missing }
        guard v.out.contains(": \(uri)") else { return .broken }
        let p = runner.run("/usr/bin/lpstat", ["-p", queue])
        guard p.status == 0, p.out.contains("enabled") else { return .broken }
        let a = runner.run("/usr/bin/lpstat", ["-a", queue])
        guard a.status == 0, a.out.contains("accepting requests"), !a.out.contains("not accepting") else { return .broken }
        return .ready
    }

    /// Removes stale queues, (re)creates the Sharp queue and enables it.
    /// Retries everything once with an admin prompt if a step is refused.
    public func repair(makeDefault: Bool) throws {
        guard reachable() else { throw SetupError(description: SetupStatus.unreachable.message(host: host)) }

        var steps: [(String, [String])] = []
        for stale in staleQueues where runner.run("/usr/bin/lpstat", ["-v", stale]).status == 0 {
            steps.append(("/usr/bin/cancel", ["-a", stale]))
            steps.append(("/usr/sbin/lpadmin", ["-x", stale]))
        }
        steps.append(("/usr/sbin/lpadmin", ["-p", queue, "-E", "-v", uri, "-m", "everywhere",
                                            "-D", "Sharp AR-6020D", "-L", "Shared from \(host)",
                                            // one failed job must not pause the whole queue
                                            "-o", "printer-error-policy=abort-job"]))
        steps.append(("/usr/sbin/cupsenable", [queue]))
        steps.append(("/usr/sbin/cupsaccept", [queue]))

        var failed: String?
        for (path, args) in steps {
            let r = runner.run(path, args)
            if r.status != 0 { failed = r.out; break }
        }
        if failed != nil {
            let line = steps.map { ([$0.0] + $0.1.map(shellQuote)).joined(separator: " ") }.joined(separator: " && ")
            let r = runner.runAsAdmin(line)
            if r.status != 0 {
                throw SetupError(description: "Could not set up the printer: \(r.out.isEmpty ? (failed ?? "") : r.out)")
            }
        }
        if makeDefault {
            _ = runner.run("/usr/bin/lpoptions", ["-d", queue])
        }
    }
}
