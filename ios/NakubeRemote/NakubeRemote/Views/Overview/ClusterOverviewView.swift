import SwiftUI

struct ClusterOverviewView: View {
    let host: String
    let context: ClusterContext
    @State private var overview: OverviewBody?
    @State private var errorText: String?
    @State private var loading = false
    @State private var updatedAt: Date?
    @State private var refreshID = UUID()
    @State private var requestID = UUID()

    var body: some View {
        List {
            if let errorText {
                Section {
                    ErrorMessageView(
                        title: overview == nil ? "Couldn’t load overview" : "Couldn’t refresh overview",
                        message: errorText
                    )
                    Button("Try Again") { refreshID = UUID() }
                        .disabled(loading)
                        .accessibilityIdentifier("overview.retry")
                }
            }
            if let overview, overview.context == context.name {
                if let charts = overview.charts {
                    Section {
                        ResourceUsageChart(overview: overview, charts: charts)
                    } header: {
                        Text("Resource Usage")
                    } footer: {
                        Text("Current usage compared with allocatable capacity. The dashed line marks 100%.")
                    }
                    Section("Cluster Health") {
                        ClusterHealthChart(
                            title: "Nodes", healthyLabel: "Ready", otherLabel: "Not ready",
                            healthy: charts.nodesReady, total: charts.nodesTotal, color: .green
                        )
                        ClusterHealthChart(
                            title: "Pods", healthyLabel: "Running", otherLabel: "Other phases",
                            healthy: charts.podsRunning, total: charts.podsTotal, color: .blue
                        )
                    }
                    Section("Warnings") {
                        Label(overview.warnings, systemImage: "exclamationmark.triangle")
                    }
                } else {
                    Section("Cluster Overview") {
                        Group {
                            LabeledContent("Nodes", value: overview.nodes)
                            LabeledContent("Pods", value: overview.pods)
                            LabeledContent("Warnings", value: overview.warnings)
                            LabeledContent("CPU", value: overview.cpu)
                            LabeledContent("Memory", value: overview.memory)
                        }
                        .monospacedDigit()
                        Text("Update and restart NaKube Desktop to enable charts.")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                }
                if let updatedAt {
                    Section {
                        let time = updatedAt.formatted(date: .omitted, time: .standard)
                        Text(errorText == nil ? "Updated \(time)" : "Stale · Last updated \(time)")
                            .font(.caption).foregroundStyle(.secondary).monospacedDigit()
                    }
                }
            } else if loading {
                OverviewSkeleton()
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel("Loading cluster overview")
            }
        }
        .accessibilityIdentifier("cluster.overview")
        .navigationTitle("Overview")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                if loading && overview != nil {
                    ProgressView().accessibilityLabel("Refreshing overview")
                } else {
                    Button { refreshID = UUID() } label: {
                        Label("Refresh Overview", systemImage: "arrow.clockwise")
                    }
                    .disabled(loading)
                }
            }
        }
        .refreshable { await refresh() }
        .task(id: refreshID) { await refresh() }
        .onDisappear {
            requestID = UUID()
            loading = false
        }
    }

    @MainActor
    private func refresh() async {
        let id = UUID()
        requestID = id
        loading = true
        if overview == nil { errorText = nil }
        defer { if requestID == id { loading = false } }
        do {
            let result = try await DesktopAPI(host: host).overview(context: context.name)
            try Task.checkCancellation()
            guard requestID == id else { return }
            overview = result
            updatedAt = Date()
            errorText = nil
        } catch {
            guard !Task.isCancelled, requestID == id else { return }
            errorText = connectionMessage(error)
        }
    }
}
