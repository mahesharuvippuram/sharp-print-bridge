import Foundation
import SetupCore

// Minimal test harness (see Package.swift for why this isn't XCTest).
var failures = 0
var current = ""
func check(_ ok: Bool, _ msg: @autoclosure () -> String, line: Int = #line) {
    if !ok { failures += 1; print("  FAIL [\(current)] line \(line): \(msg())") }
}
func test(_ name: String, _ body: () throws -> Void) {
    current = name
    let before = failures
    do { try body() } catch { failures += 1; print("  FAIL [\(name)] threw \(error)") }
    print(failures == before ? "PASS \(name)" : "FAIL \(name)")
}

let uri = "ipp://printpc.local:631/ipp/print"
func setup(_ f: FakeRunner, stale: [String] = ["Old_Sharp"]) -> PrinterSetup { PrinterSetup(runner: f, uri: uri, staleQueues: stale) }

/// Fake runner: answers by matching "path arg arg..." prefixes; records calls.
final class FakeRunner: CommandRunner {
    var rules: [(String, Int32, String)] = []
    var ran: [String] = []
    var adminRan: [String] = []
    var adminStatus: Int32 = 0
    func on(_ prefix: String, _ status: Int32, _ out: String = "") -> FakeRunner { rules.append((prefix, status, out)); return self }
    func run(_ path: String, _ args: [String]) -> (status: Int32, out: String) {
        let line = ([path] + args).joined(separator: " ")
        ran.append(line)
        for (p, s, o) in rules where line.hasPrefix(p) { return (s, o) }
        return (0, "")
    }
    func runAsAdmin(_ shell: String) -> (status: Int32, out: String) {
        adminRan.append(shell)
        return (adminStatus, "")
    }
    func didRun(_ prefix: String) -> Bool { ran.contains { $0.hasPrefix(prefix) } }
    func index(_ prefix: String) -> Int? { ran.firstIndex { $0.hasPrefix(prefix) } }
}

func reachable(_ f: FakeRunner) -> FakeRunner { f.on("/usr/bin/nc -z -G 5 printpc.local 631", 0) }
func healthy(_ f: FakeRunner) -> FakeRunner {
    reachable(f)
        .on("/usr/bin/lpstat -v Sharp_AR6020D", 0, "device for Sharp_AR6020D: \(uri)\n")
        .on("/usr/bin/lpstat -p Sharp_AR6020D", 0, "printer Sharp_AR6020D is idle.  enabled since Tue Dec  1\n")
        .on("/usr/bin/lpstat -a Sharp_AR6020D", 0, "Sharp_AR6020D accepting requests since Tue Dec  1\n")
}

test("unreachable") {
    let f = FakeRunner().on("/usr/bin/nc", 1)
    check(setup(f).check() == .unreachable, "want unreachable")
}
test("ready") {
    check(setup(healthy(FakeRunner())).check() == .ready, "want ready")
}
test("missing") {
    let f = reachable(FakeRunner()).on("/usr/bin/lpstat -v Sharp_AR6020D", 1, "lpstat: Invalid destination name")
    check(setup(f).check() == .missing, "want missing")
}
test("broken wrong URI") {
    let f = reachable(FakeRunner())
        .on("/usr/bin/lpstat -v Sharp_AR6020D", 0, "device for Sharp_AR6020D: smb://printpc/Sharp\n")
    check(setup(f).check() == .broken, "want broken")
}
test("broken disabled") {
    let f = reachable(FakeRunner())
        .on("/usr/bin/lpstat -v Sharp_AR6020D", 0, "device for Sharp_AR6020D: \(uri)\n")
        .on("/usr/bin/lpstat -p Sharp_AR6020D", 0, "printer Sharp_AR6020D disabled since Tue Dec  1 -\n\treason unknown\n")
        .on("/usr/bin/lpstat -a Sharp_AR6020D", 0, "Sharp_AR6020D accepting requests since Tue Dec  1\n")
    check(setup(f).check() == .broken, "want broken")
}
test("broken not accepting") {
    let f = reachable(FakeRunner())
        .on("/usr/bin/lpstat -v Sharp_AR6020D", 0, "device for Sharp_AR6020D: \(uri)\n")
        .on("/usr/bin/lpstat -p Sharp_AR6020D", 0, "printer Sharp_AR6020D is idle.  enabled since Tue Dec  1\n")
        .on("/usr/bin/lpstat -a Sharp_AR6020D", 0, "Sharp_AR6020D not accepting requests since Tue Dec  1 -\n")
    check(setup(f).check() == .broken, "want broken")
}
test("repair removes stale queue first") {
    let f = reachable(FakeRunner()).on("/usr/bin/lpstat -v Old_Sharp", 0, "device for Old_Sharp: smb://printpc/Sharp\n")
    try setup(f).repair(makeDefault: false)
    guard let c = f.index("/usr/bin/cancel -a Old_Sharp"),
          let x = f.index("/usr/sbin/lpadmin -x Old_Sharp"),
          let add = f.index("/usr/sbin/lpadmin -p Sharp_AR6020D") else {
        check(false, "missing commands: \(f.ran)"); return
    }
    check(c < x && x < add, "order wrong: \(f.ran)")
}
test("repair skips absent stale queue") {
    let f = reachable(FakeRunner()).on("/usr/bin/lpstat -v Old_Sharp", 1)
    try setup(f).repair(makeDefault: false)
    check(!f.didRun("/usr/sbin/lpadmin -x"), "should not delete: \(f.ran)")
}
test("repair adds queue") {
    let f = reachable(FakeRunner()).on("/usr/bin/lpstat -v Old_Sharp", 1)
    try setup(f).repair(makeDefault: false)
    check(f.ran.contains("/usr/sbin/lpadmin -p Sharp_AR6020D -E -v \(uri) -m everywhere -D Sharp AR-6020D -L Shared from printpc.local -o printer-error-policy=abort-job"), "lpadmin: \(f.ran)")
    check(f.ran.contains("/usr/sbin/cupsenable Sharp_AR6020D"), "cupsenable")
    check(f.ran.contains("/usr/sbin/cupsaccept Sharp_AR6020D"), "cupsaccept")
    check(!f.didRun("/usr/bin/lpoptions"), "should not set default")
    check(f.adminRan.isEmpty, "no admin needed")
}
test("repair falls back to admin") {
    let f = reachable(FakeRunner())
        .on("/usr/bin/lpstat -v Old_Sharp", 1)
        .on("/usr/sbin/lpadmin -p", 1, "lpadmin: Forbidden")
    try setup(f).repair(makeDefault: false)
    check(f.adminRan.count == 1, "admin runs: \(f.adminRan)")
    let s = f.adminRan.first ?? ""
    check(s.hasPrefix("/usr/sbin/lpadmin '-p' 'Sharp_AR6020D'") && s.contains("'\(uri)'") && s.contains("'Sharp AR-6020D'"), "quoted lpadmin: \(s)")
    check(s.contains(" && '/usr/sbin/cupsenable' 'Sharp_AR6020D'") || s.contains(" && /usr/sbin/cupsenable 'Sharp_AR6020D'"), "chained: \(s)")
}
test("repair admin failure throws") {
    let f = reachable(FakeRunner())
        .on("/usr/bin/lpstat -v Old_Sharp", 1)
        .on("/usr/sbin/lpadmin -p", 1, "lpadmin: Forbidden")
    f.adminStatus = 1
    var threw = false
    do { try setup(f).repair(makeDefault: false) } catch { threw = true }
    check(threw, "should throw when admin run fails")
}
test("repair unreachable throws") {
    let f = FakeRunner().on("/usr/bin/nc", 1)
    var threw = false
    do { try setup(f).repair(makeDefault: false) } catch { threw = true }
    check(threw && !f.didRun("/usr/sbin/lpadmin"), "should throw before changing anything")
}
test("make default") {
    let f = reachable(FakeRunner()).on("/usr/bin/lpstat -v Old_Sharp", 1)
    try setup(f).repair(makeDefault: true)
    check(f.ran.contains("/usr/bin/lpoptions -d Sharp_AR6020D"), "lpoptions: \(f.ran)")
}
test("system runner forces English output") {
    let r = SystemRunner().run("/usr/bin/env", [])
    check(r.out.contains("LC_ALL=C") && r.out.contains("LANG=C"), "env: \(r.out)")
}
test("no stale queues by default") {
    let f = reachable(FakeRunner())
    try PrinterSetup(runner: f, uri: uri).repair(makeDefault: false)
    check(!f.didRun("/usr/bin/lpstat -v Old_Sharp") && !f.didRun("/usr/sbin/lpadmin -x"), "ran \(f.ran)")
}
test("uri from typed host") {
    check(bridgeURI(forHost: "printpc") == "ipp://printpc:631/ipp/print", "plain name")
    check(bridgeURI(forHost: " 192.168.1.20 ") == "ipp://192.168.1.20:631/ipp/print", "ip with spaces")
    check(bridgeURI(forHost: "\\\\PRINT-PC") == "ipp://PRINT-PC:631/ipp/print", "UNC prefix stripped")
    check(bridgeURI(forHost: "") == nil, "empty")
    check(bridgeURI(forHost: "a b") == nil, "space inside")
    check(bridgeURI(forHost: "x'; rm -rf /") == nil, "injection")
}
test("pick bridge from Bonjour results") {
    let other = BonjourService(name: "HP LaserJet", host: "hp.local.", port: 631, txt: ["ty": "HP LaserJet"])
    let ours = BonjourService(name: "Sharp AR-6020D", host: "printpc.local.", port: 631, txt: ["bridge": "sharp-print-bridge", "rp": "ipp/print"])
    check(pickBridge([other, ours]) == "ipp://printpc.local:631/ipp/print", "got \(String(describing: pickBridge([other, ours])))")
    check(pickBridge([other]) == nil, "must ignore other printers")
}
test("host store remembers") {
    let d = UserDefaults(suiteName: "SetupCoreChecks-\(UUID().uuidString)")!
    let store = HostStore(defaults: d)
    check(store.uri == nil, "starts empty")
    store.uri = "ipp://printpc:631/ipp/print"
    check(HostStore(defaults: d).uri == "ipp://printpc:631/ipp/print", "persisted")
}
test("unreachable message names host") {
    check(SetupStatus.unreachable.message(host: "printpc") == "Printer PC printpc is off or not reachable", SetupStatus.unreachable.message(host: "printpc"))
}
test("shell quoting") {
    check(shellQuote("it's") == "'it'\\''s'", shellQuote("it's"))
}

print(failures == 0 ? "ALL PASSED" : "\(failures) FAILURE(S)")
exit(failures == 0 ? 0 : 1)
