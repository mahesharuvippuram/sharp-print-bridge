import Foundation

/// Runs system commands. Abstracted so setup logic can be tested with a fake.
public protocol CommandRunner {
    func run(_ path: String, _ args: [String]) -> (status: Int32, out: String)
    /// Runs a /bin/sh command line with an administrator password prompt.
    func runAsAdmin(_ shell: String) -> (status: Int32, out: String)
}

/// Quotes a string for /bin/sh.
public func shellQuote(_ s: String) -> String {
    "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'"
}

public struct SystemRunner: CommandRunner {
    public init() {}

    public func run(_ path: String, _ args: [String]) -> (status: Int32, out: String) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: path)
        p.arguments = args
        // lpstat output is parsed, so it must not be translated.
        var env = ProcessInfo.processInfo.environment
        env["LC_ALL"] = "C"
        env["LANG"] = "C"
        p.environment = env
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = pipe
        do { try p.run() } catch { return (127, "\(error)") }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return (p.terminationStatus, String(decoding: data, as: UTF8.self))
    }

    public func runAsAdmin(_ shell: String) -> (status: Int32, out: String) {
        let escaped = shell.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
        let source = "do shell script \"\(escaped)\" with administrator privileges"
        var err: NSDictionary?
        guard let script = NSAppleScript(source: source) else { return (1, "could not build script") }
        let result = script.executeAndReturnError(&err)
        if let err = err {
            return (1, (err[NSAppleScript.errorMessage] as? String) ?? "\(err)")
        }
        return (0, result.stringValue ?? "")
    }
}
