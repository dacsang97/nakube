import SwiftUI

struct PodLogsView: View {
    private enum StreamState {
        case connecting
        case connected(waitingForOutput: Bool)
        case ended(message: String?)
    }

    let host: String
    let context: ClusterContext
    let pod: Workload

    @State private var selectedContainer: String
    @State private var lines: [LogLine] = []
    @State private var nextLineID = 0
    @State private var streamState: StreamState = .connecting
    @State private var streamID = UUID()
    @State private var atBottom = true
    @State private var userScrolling = false
    @State private var followsTail = true

    private static let bottomID = "logs.bottom"

    init(host: String, context: ClusterContext, pod: Workload) {
        self.host = host
        self.context = context
        self.pod = pod
        _selectedContainer = State(initialValue: Self.preferredContainer(pod.containers))
    }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 2) {
                    ForEach(lines) { line in
                        Text(line.text)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    tailAnchor
                        .id(Self.bottomID)
                }
                .padding(.horizontal, 12)
                .padding(.top, 8)
            }
            .background(Color(.systemBackground))
            .modifier(LogTailTracking(atBottom: $atBottom, userScrolling: $userScrolling))
            .onChange(of: atBottom) { _, isAtTail in
                if isAtTail || userScrolling { followsTail = isAtTail }
            }
            .onChange(of: userScrolling) {
                // Keep the user's position after a drag or fling, even when more logs arrive.
                followsTail = atBottom
            }
            // Watch the newest id, not the count: the count stops changing once the buffer is full.
            .onChange(of: lines.last?.id) {
                // Never move content while the finger owns the scroll view or its fling is
                // still settling; the next line after it comes to rest at the tail catches up.
                guard followsTail, !userScrolling else { return }
                proxy.scrollTo(Self.bottomID, anchor: .bottom)
            }
            .overlay(alignment: .bottom) {
                if !followsTail && !lines.isEmpty {
                    Button {
                        followsTail = true
                        proxy.scrollTo(Self.bottomID, anchor: .bottom)
                    } label: {
                        Label("Jump to Latest", systemImage: "arrow.down")
                            .font(.subheadline.weight(.semibold))
                            .padding(.horizontal, 4)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderedProminent)
                    .buttonBorderShape(.capsule)
                    .padding(.bottom, 12)
                    .transition(.opacity)
                    .accessibilityIdentifier("workloads.pod.logs.jumpToLatest")
                }
            }
            .animation(.easeOut(duration: 0.2), value: followsTail)
        }
        .safeAreaInset(edge: .top, spacing: 0) { streamStatus }
        .navigationTitle("Logs")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .principal) {
                VStack(spacing: 1) {
                    // Pod names differ by their trailing hash, so keep the end visible.
                    Text(pod.name).font(.headline)
                        .lineLimit(1).truncationMode(.middle)
                    Text(selectedContainer).font(.caption).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                }
            }
            ToolbarItem(placement: .primaryAction) {
                Menu {
                    Picker("Container", selection: $selectedContainer) {
                        ForEach(pod.containers) { container in
                            Text(container.name).tag(container.name)
                        }
                    }
                    Divider()
                    Button {
                        reconnect(clear: false)
                    } label: {
                        Label("Reconnect", systemImage: "arrow.clockwise")
                    }
                    Button {
                        reconnect(clear: true)
                    } label: {
                        Label("Clear and Reconnect", systemImage: "trash")
                    }
                } label: {
                    Label("Log Options", systemImage: "ellipsis.circle")
                }
            }
        }
        .task(id: streamID) { [id = streamID, container = selectedContainer] in
            await stream(id: id, container: container)
        }
        .onChange(of: selectedContainer) { reconnect(clear: true) }
        .accessibilityIdentifier("workloads.pod.logs")
    }

    @ViewBuilder
    private var tailAnchor: some View {
        let anchor = Color.clear.frame(height: 1).padding(.bottom, 8)
        if #available(iOS 18.0, *) {
            anchor
        } else {
            anchor
                .onGeometryChange(for: Bool.self) { geometry in
                    guard let viewport = geometry.bounds(of: .scrollView) else { return false }
                    return geometry.frame(in: .scrollView).maxY <= viewport.height + 1
                } action: { isAtTail in
                    atBottom = isAtTail
                }
                .onDisappear { atBottom = false }
        }
    }

    @ViewBuilder
    private var streamStatus: some View {
        switch streamState {
        case .connecting:
            statusBar {
                ProgressView(lines.isEmpty ? "Connecting…" : "Reconnecting…")
            }
        case .connected(waitingForOutput: true):
            statusBar {
                Text("Waiting for log output").foregroundStyle(.secondary)
            }
        case .connected(waitingForOutput: false):
            EmptyView()
        case .ended(let message):
            statusBar {
                ErrorMessageView(title: "Log stream ended", message: message ?? "The connection closed.")
                if !selectedContainer.isEmpty {
                    Button {
                        reconnect(clear: false)
                    } label: {
                        Text("Reconnect")
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.bordered)
                }
            }
        }
    }

    private func statusBar<Content: View>(@ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 4, content: content)
            .font(.subheadline)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.bar)
    }

    @MainActor
    private func stream(id: UUID, container: String) async {
        guard !Task.isCancelled, id == streamID, container == selectedContainer else { return }
        guard !container.isEmpty else {
            streamState = .ended(message: "This pod has no regular containers.")
            return
        }
        streamState = .connecting
        do {
            try await DesktopAPI(host: host).streamLogs(
                context: context.name,
                namespace: pod.namespace,
                pod: pod.name,
                container: container,
                onConnected: {
                    guard !Task.isCancelled, id == streamID, container == selectedContainer else { return }
                    streamState = .connected(waitingForOutput: true)
                }
            ) { line in
                guard !Task.isCancelled, id == streamID, container == selectedContainer else { return }
                if case .connected(waitingForOutput: true) = streamState {
                    streamState = .connected(waitingForOutput: false)
                }
                append(line)
            }
            guard !Task.isCancelled, id == streamID, container == selectedContainer else { return }
            streamState = .ended(message: nil)
        } catch {
            guard !Task.isCancelled, id == streamID, container == selectedContainer else { return }
            streamState = .ended(message: connectionMessage(error))
        }
    }

    @MainActor
    private func append(_ text: String) {
        lines.append(LogLine(id: nextLineID, text: text))
        nextLineID += 1
        if lines.count > 1_000 {
            lines.removeFirst(lines.count - 1_000)
        }
    }

    private func reconnect(clear: Bool) {
        if clear {
            lines.removeAll(keepingCapacity: true)
            followsTail = true
        }
        streamState = .connecting
        streamID = UUID()
    }

    private static func preferredContainer(_ containers: [WorkloadContainer]) -> String {
        let sidecars = Set(["istio-proxy", "linkerd-proxy", "envoy", "vault-agent"])
        return containers.first(where: { !sidecars.contains($0.name) })?.name ?? containers.first?.name ?? ""
    }
}

/// Reports whether the log is scrolled to its tail and whether the user is driving the scroll.
private struct LogTailTracking: ViewModifier {
    @Binding var atBottom: Bool
    @Binding var userScrolling: Bool
    @GestureState private var legacyDragging = false

    func body(content: Content) -> some View {
        if #available(iOS 18.0, *) {
            content
                .onScrollGeometryChange(for: Bool.self) { geometry in
                    // A line of slack so a fling that lands a few points short still follows.
                    geometry.visibleRect.maxY >= geometry.contentSize.height - 24
                } action: { _, isAtTail in
                    atBottom = isAtTail
                }
                .onScrollPhaseChange { _, phase in
                    // .animating is our own scrollTo, so only finger-driven phases block following.
                    userScrolling = phase == .tracking || phase == .interacting || phase == .decelerating
                }
        } else {
            content
                .simultaneousGesture(
                    DragGesture().updating($legacyDragging) { _, dragging, _ in
                        dragging = true
                    }
                )
                .onChange(of: legacyDragging) { _, dragging in
                    // After release, tail geometry keeps following suspended until
                    // the scroll view actually reaches the bottom.
                    userScrolling = dragging
                }
        }
    }
}

private struct LogLine: Identifiable {
    let id: Int
    let text: String
}
