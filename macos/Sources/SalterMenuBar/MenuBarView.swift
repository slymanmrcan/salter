import AppKit
import SalterCore
import SwiftUI

struct MenuBarView: View {
    @Bindable var vm: MenuBarViewModel

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()

            if let banner = vm.banner {
                bannerView(banner)
                Divider()
            }

            if let error = vm.listError {
                errorState(error)
            } else if vm.items.isEmpty && vm.isLoading {
                loadingState
            } else if vm.items.isEmpty {
                emptyState
            } else {
                columnHeaders
                Divider()
                appList
            }

            Divider()
            footerBar
        }
        .frame(width: 375)
        .onAppear { vm.panelOpened() }
        .onDisappear { vm.panelClosed() }
    }

    // MARK: - Üst çubuk

    private var headerBar: some View {
        HStack(spacing: 8) {
            Text("Salter")
                .font(.headline)

            Text("\(vm.appCount) açık")
                .font(.caption.weight(.medium))
                .foregroundStyle(.secondary)
                .padding(.horizontal, 7)
                .padding(.vertical, 2)
                .background(.quaternary, in: Capsule())

            if vm.isDryRun {
                Text("DRY-RUN")
                    .font(.caption2.weight(.bold))
                    .foregroundStyle(.black)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(Color.yellow, in: Capsule())
            }

            Spacer()

            if vm.isLoading {
                ProgressView()
                    .controlSize(.small)
                    .scaleEffect(0.75)
            }

            Button {
                vm.refreshNow()
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 12, weight: .medium))
            }
            .buttonStyle(.borderless)
            .help("Listeyi yenile")
            .disabled(vm.stoppingID != nil)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
    }

    // MARK: - Bildirim bandı

    private func bannerView(_ banner: BannerMessage) -> some View {
        let icon: String
        let tint: Color
        switch banner.kind {
        case .info:
            icon = "checkmark.circle.fill"
            tint = .green
        case .warning:
            icon = "exclamationmark.triangle.fill"
            tint = .orange
        case .error:
            icon = "xmark.octagon.fill"
            tint = .red
        }

        return HStack(alignment: .top, spacing: 8) {
            Image(systemName: icon)
                .foregroundStyle(tint)
                .font(.system(size: 13))
                .padding(.top, 1)

            Text(banner.text)
                .font(.caption)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)

            Button {
                vm.dismissBanner()
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.borderless)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(tint.opacity(0.10))
    }

    // MARK: - Sıralama başlıkları

    private var columnHeaders: some View {
        HStack(spacing: 6) {
            Text("Uygulama")
                .font(.caption2.weight(.semibold))
                .foregroundStyle(.secondary)

            Spacer()

            sortButton("CPU", column: .cpu)
                .frame(width: 52, alignment: .trailing)

            sortButton("RAM", column: .memory)
                .frame(width: 62, alignment: .trailing)

            Color.clear
                .frame(width: 68, height: 1)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 5)
        .background(.quaternary.opacity(0.35))
    }

    private func sortButton(_ title: String, column: SortColumn) -> some View {
        let active = vm.sortColumn == column
        let arrow = vm.sortDirection == .descending ? "↓" : "↑"
        return Button {
            vm.toggleSort(column)
        } label: {
            HStack(spacing: 2) {
                Text(title)
                if active {
                    Text(arrow)
                }
            }
            .font(.caption2.weight(active ? .bold : .semibold))
            .foregroundStyle(active ? .primary : .secondary)
        }
        .buttonStyle(.plain)
        .help("\(title) değerine göre sırala")
    }

    // MARK: - Liste

    private var appList: some View {
        ScrollView {
            LazyVStack(spacing: 1) {
                ForEach(vm.sortedItems) { item in
                    appRow(item)
                }
            }
            .padding(.vertical, 4)
        }
        .frame(maxHeight: 340)
    }

    private func appRow(_ item: ServiceItem) -> some View {
        let isConfirming = vm.confirmingID == item.id
        let isStopping = vm.stoppingID == item.id

        return HStack(spacing: 8) {
            Image(nsImage: AppIconCache.shared.icon(forPath: item.path))
                .resizable()
                .interpolation(.high)
                .frame(width: 22, height: 22)

            VStack(alignment: .leading, spacing: 1) {
                Text(item.name)
                    .font(.system(size: 12.5, weight: .medium))
                    .lineLimit(1)
                    .truncationMode(.tail)

                if item.isMenuBarApp {
                    Text("menü çubuğu")
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            if !isConfirming {
                Text(SalterFormat.cpu(item.cpu, sampled: vm.cpuSampled))
                    .font(.system(size: 11.5).monospacedDigit())
                    .foregroundStyle(.secondary)
                    .frame(width: 52, alignment: .trailing)

                Text(SalterFormat.memory(item.memBytes))
                    .font(.system(size: 11.5, weight: .medium).monospacedDigit())
                    .foregroundStyle(.primary)
                    .frame(width: 62, alignment: .trailing)
            }

            actionCell(item: item, isConfirming: isConfirming, isStopping: isStopping)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 5)
        .background(isConfirming ? Color.red.opacity(0.08) : Color.clear)
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private func actionCell(item: ServiceItem, isConfirming: Bool, isStopping: Bool) -> some View {
        if item.isLocked {
            HStack {
                Spacer()
                Image(systemName: "lock.fill")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .help(item.lockReason)
            }
            .frame(width: 68)
        } else if isStopping {
            HStack {
                Spacer()
                ProgressView()
                    .controlSize(.small)
                    .scaleEffect(0.75)
            }
            .frame(width: 68)
        } else if isConfirming {
            HStack(spacing: 4) {
                Button("Onayla") {
                    vm.confirmClose(item)
                }
                .buttonStyle(.borderedProminent)
                .tint(.red)
                .controlSize(.mini)

                Button {
                    vm.cancelClose()
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 10, weight: .semibold))
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)
                .help("Vazgeç")
            }
        } else {
            HStack {
                Spacer()
                Button("Kapat") {
                    vm.requestClose(item)
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)
                .disabled(vm.stoppingID != nil)
            }
            .frame(width: 68)
        }
    }

    // MARK: - Boş / yükleme / hata durumları

    private var loadingState: some View {
        VStack(spacing: 8) {
            ProgressView()
                .controlSize(.small)
            Text("Uygulamalar okunuyor…")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 36)
    }

    private var emptyState: some View {
        Text("Açık uygulama bulunamadı.")
            .font(.caption)
            .foregroundStyle(.secondary)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 36)
    }

    private func errorState(_ message: String) -> some View {
        VStack(spacing: 10) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.title3)
                .foregroundStyle(.orange)

            Text(message)
                .font(.caption)
                .multilineTextAlignment(.center)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)

            Button("Tekrar Dene") {
                vm.refreshNow()
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.small)
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 16)
        .padding(.vertical, 24)
    }

    // MARK: - Alt çubuk

    private var footerBar: some View {
        HStack {
            Text("Ölçümler ana sürece aittir")
                .font(.caption2)
                .foregroundStyle(.secondary)

            Spacer()

            Button("Çık") {
                NSApplication.shared.terminate(nil)
            }
            .buttonStyle(.borderless)
            .font(.caption)
            .foregroundStyle(.secondary)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
    }
}
