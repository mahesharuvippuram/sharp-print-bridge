import Foundation

/// Port and path the print bridge serves IPP on.
public let bridgePort = 631
public let bridgePath = "/ipp/print"

/// Builds the bridge URI from what a user typed (a PC name or IP address).
/// Returns nil for anything that isn't a plain host name or address.
public func bridgeURI(forHost typed: String) -> String? {
    var h = typed.trimmingCharacters(in: .whitespacesAndNewlines)
    while h.hasPrefix("\\") { h.removeFirst() }
    guard !h.isEmpty, h.count <= 253,
          h.range(of: #"^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$"#, options: .regularExpression) != nil
    else { return nil }
    return "ipp://\(h):\(bridgePort)\(bridgePath)"
}

/// One `_ipp._tcp` service seen on the network.
public struct BonjourService: Equatable {
    public let name: String
    public let host: String
    public let port: Int
    public let txt: [String: String]

    public init(name: String, host: String, port: Int, txt: [String: String]) {
        self.name = name
        self.host = host
        self.port = port
        self.txt = txt
    }
}

/// Picks the Sharp print bridge (it advertises TXT bridge=sharp-print-bridge).
public func pickBridge(_ services: [BonjourService]) -> String? {
    guard let s = services.first(where: { $0.txt["bridge"] == "sharp-print-bridge" }) else { return nil }
    var host = s.host
    if host.hasSuffix(".") { host.removeLast() }
    let path = s.txt["rp"].map { "/" + $0 } ?? bridgePath
    return "ipp://\(host):\(s.port)\(path)"
}

/// Remembers the bridge URI between launches.
public final class HostStore {
    private let defaults: UserDefaults
    private let key = "bridgeURI"

    public init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    public var uri: String? {
        get { defaults.string(forKey: key) }
        set { defaults.set(newValue, forKey: key) }
    }
}

/// Browses `_ipp._tcp` on the local network for a few seconds.
public final class BonjourBrowser: NSObject, NetServiceBrowserDelegate, NetServiceDelegate {
    private var found: [NetService] = []
    private var resolved: [BonjourService] = []
    private var pending = 0

    /// Blocks the calling (background) thread for up to `timeout` seconds.
    public static func find(timeout: TimeInterval = 4) -> [BonjourService] {
        let b = BonjourBrowser()
        let browser = NetServiceBrowser()
        browser.delegate = b
        browser.searchForServices(ofType: "_ipp._tcp.", inDomain: "local.")
        let end = Date().addingTimeInterval(timeout)
        while Date() < end {
            RunLoop.current.run(mode: .default, before: min(end, Date().addingTimeInterval(0.2)))
            if !b.resolved.isEmpty && b.pending == 0 && pickBridge(b.resolved) != nil { break }
        }
        browser.stop()
        return b.resolved
    }

    public func netServiceBrowser(_ browser: NetServiceBrowser, didFind service: NetService, moreComing: Bool) {
        found.append(service)
        pending += 1
        service.delegate = self
        service.resolve(withTimeout: 3)
    }

    public func netServiceDidResolveAddress(_ sender: NetService) {
        pending -= 1
        var txt: [String: String] = [:]
        if let data = sender.txtRecordData() {
            for (k, v) in NetService.dictionary(fromTXTRecord: data) {
                txt[k] = String(decoding: v, as: UTF8.self)
            }
        }
        resolved.append(BonjourService(name: sender.name, host: sender.hostName ?? "", port: sender.port, txt: txt))
    }

    public func netService(_ sender: NetService, didNotResolve errorDict: [String: NSNumber]) {
        pending -= 1
    }
}
