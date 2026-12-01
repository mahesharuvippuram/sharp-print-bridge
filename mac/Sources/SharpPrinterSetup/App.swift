import SwiftUI
import SetupCore

@main
struct SharpPrinterSetupApp: App {
    @NSApplicationDelegateAdaptor private var delegate: AppDelegate

    var body: some Scene {
        WindowGroup("Sharp Printer Setup") {
            ContentView()
                .frame(width: 400, height: 230)
        }
        .windowResizability(.contentSize)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        NSApp.activate(ignoringOtherApps: true)
    }
}

/// What the window shows.
enum Phase: Equatable {
    case searching
    case needsHost          // nothing found on the network: ask for the PC
    case status(SetupStatus)
}

@MainActor
final class SetupModel: ObservableObject {
    @Published var phase: Phase = .searching
    @Published var busy = false
    @Published var error: String?
    @Published var makeDefault = false
    @Published var typedHost = ""

    private let store = HostStore()

    var host: String {
        guard let uri = store.uri else { return "" }
        return URL(string: uri)?.host ?? ""
    }

    private func setup(_ uri: String) -> PrinterSetup { PrinterSetup(runner: SystemRunner(), uri: uri) }

    func start() {
        if let uri = store.uri {
            check(uri)
        } else {
            discover()
        }
    }

    func discover() {
        phase = .searching
        error = nil
        busy = true
        Task.detached {
            let uri = pickBridge(BonjourBrowser.find())
            await MainActor.run {
                self.busy = false
                if let uri {
                    self.store.uri = uri
                    self.check(uri)
                } else {
                    self.phase = .needsHost
                }
            }
        }
    }

    func useTypedHost() {
        guard let uri = bridgeURI(forHost: typedHost) else {
            error = "Type just the PC's name or IP address, for example PRINT-PC or 192.168.1.20."
            return
        }
        store.uri = uri
        check(uri)
    }

    func changePC() {
        store.uri = nil
        typedHost = ""
        phase = .needsHost
    }

    func check(_ uri: String) {
        busy = true
        error = nil
        let setup = setup(uri)
        Task.detached {
            let s = setup.check()
            await MainActor.run { self.phase = .status(s); self.busy = false }
        }
    }

    func repair() {
        guard let uri = store.uri else { return }
        busy = true
        error = nil
        let setup = setup(uri)
        let makeDefault = self.makeDefault
        Task.detached {
            let message: String?
            do { try setup.repair(makeDefault: makeDefault); message = nil } catch { message = "\(error)" }
            let s = setup.check()
            await MainActor.run {
                self.error = message
                self.phase = .status(s)
                self.busy = false
            }
        }
    }
}

struct ContentView: View {
    @StateObject private var model = SetupModel()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                Image(systemName: icon)
                    .font(.system(size: 28))
                    .foregroundStyle(color)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Sharp AR-6020D").font(.headline)
                    Text(statusText).foregroundStyle(.secondary)
                }
                Spacer()
            }
            if model.phase == .needsHost {
                TextField("Print PC name or IP address", text: $model.typedHost)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { model.useTypedHost() }
            }
            if let error = model.error {
                Text(error).font(.caption).foregroundStyle(.red).lineLimit(3)
            }
            Spacer()
            HStack {
                if case .status(let s) = model.phase, s == .missing || s == .broken {
                    Toggle("Make default printer", isOn: $model.makeDefault)
                }
                if case .status(.unreachable) = model.phase {
                    Button("Change PC") { model.changePC() }.disabled(model.busy)
                }
                Spacer()
                actionButton
            }
        }
        .padding(20)
        .onAppear { model.start() }
    }

    private var statusText: String {
        if model.busy { return model.phase == .searching ? "Looking for the print PC…" : "Checking…" }
        switch model.phase {
        case .searching: return "Looking for the print PC…"
        case .needsHost: return "Couldn't find the print PC automatically. Enter its name or IP address."
        case .status(let s): return s.message(host: model.host)
        }
    }

    @ViewBuilder private var actionButton: some View {
        switch model.phase {
        case .searching:
            ProgressView().controlSize(.small)
        case .needsHost:
            Button("Search again") { model.discover() }.disabled(model.busy)
            Button("Connect") { model.useTypedHost() }.keyboardShortcut(.defaultAction)
                .disabled(model.busy || model.typedHost.trimmingCharacters(in: .whitespaces).isEmpty)
        case .status(.missing):
            Button("Connect printer") { model.repair() }.keyboardShortcut(.defaultAction).disabled(model.busy)
        case .status(.broken):
            Button("Repair printer") { model.repair() }.keyboardShortcut(.defaultAction).disabled(model.busy)
        case .status(.unreachable):
            Button("Retry") { model.start() }.keyboardShortcut(.defaultAction).disabled(model.busy)
        case .status(.ready):
            Button("Done") { NSApp.terminate(nil) }.keyboardShortcut(.defaultAction)
        }
    }

    private var icon: String {
        switch model.phase {
        case .status(.ready): return "checkmark.circle.fill"
        case .status(.unreachable), .needsHost: return "wifi.exclamationmark"
        case .searching: return "magnifyingglass"
        default: return "printer.fill"
        }
    }

    private var color: Color {
        switch model.phase {
        case .status(.ready): return .green
        case .status(.unreachable), .needsHost: return .orange
        default: return .accentColor
        }
    }
}
