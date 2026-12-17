import AppKit
import SalterCore
import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // Dock'ta görünmesin (Info.plist LSUIElement=true ile birlikte çift güvence).
        NSApp.setActivationPolicy(.accessory)
    }
}

@main
struct SalterMenuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var vm: MenuBarViewModel

    init() {
        let env = ProcessInfo.processInfo.environment
        let args = ProcessInfo.processInfo.arguments
        let dryRun = args.contains("--dry-run") || env["SALTER_DRY_RUN"] == "1"
        let client = ProcessSalterClient(isDryRun: dryRun)
        _vm = State(initialValue: MenuBarViewModel(client: client))
    }

    var body: some Scene {
        MenuBarExtra("Salter", systemImage: "switch.2") {
            MenuBarView(vm: vm)
        }
        .menuBarExtraStyle(.window)
    }
}
