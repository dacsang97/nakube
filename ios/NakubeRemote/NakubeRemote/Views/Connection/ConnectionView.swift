import AVFoundation
import SwiftUI

private struct ConnectionAttempt: Equatable {
    let id = UUID()
    let host: String
}

struct ConnectionView: View {
    var restoring = false
    var restorationError: String?
    var onAttempt: () -> Void = {}
    let onConnect: (String, [ClusterContext]) -> Void
    @Environment(\.scenePhase) private var scenePhase
    @State private var cameraPermission = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var cameraError: String?
    @State private var connectionError: String?
    @State private var manualEntry = false
    @State private var address = ""
    @State private var attempt: ConnectionAttempt?
    @State private var scannerID = UUID()
    @State private var scanPaused = false
    @State private var scanRead = 0
    @FocusState private var addressFocused: Bool

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 24) {
                VStack(alignment: .leading, spacing: 10) {
                    Text("Connect your desktop").font(.largeTitle.bold())
                    Text(cameraPermission == .restricted
                         ? "Open NaKube on your desktop to find its connection address. Keep both devices connected to Tailscale."
                         : "Open NaKube on your desktop and scan its connection QR code. Keep both devices connected to Tailscale.")
                        .foregroundStyle(.secondary)
                }
                if restoring {
                    ProgressView("Checking your previous desktop…")
                }
                scanner
                    .frame(maxWidth: .infinity)
                    .background(Color(uiColor: .secondarySystemBackground))
                    .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
                if let attempt {
                    HStack(spacing: 12) {
                        ProgressView()
                        VStack(alignment: .leading, spacing: 4) {
                            Text("Connecting to desktop…").font(.headline)
                            Text(attempt.host).font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    Button { cancelAttempt() } label: {
                        Text("Cancel Connection").frame(maxWidth: .infinity, minHeight: 44)
                    }
                    .buttonStyle(.bordered)
                }
                if let error = connectionError ?? restorationError {
                    ErrorMessageView(title: "Connection not completed", message: error)
                }
                if scanPaused && attempt == nil && cameraPermission != .restricted {
                    Button { resumeScanning() } label: {
                        Label("Scan Again", systemImage: "qrcode.viewfinder")
                            .frame(maxWidth: .infinity, minHeight: 44)
                    }
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("connection.scanAgain")
                }
                if manualEntry {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Desktop address").font(.headline)
                        TextField("desktop.tailnet.ts.net", text: $address, axis: .vertical)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .keyboardType(.URL)
                            .textContentType(.URL)
                            .textFieldStyle(.roundedBorder)
                            .focused($addressFocused)
                            .accessibilityLabel("Desktop Tailscale address or NaKube link")
                            .disabled(attempt != nil)
                            .accessibilityIdentifier("connection.address")
                        Text("Enter the full .ts.net MagicDNS name shown on your desktop, or paste its NaKube link.")
                            .font(.footnote).foregroundStyle(.secondary)
                        Button { submit(address) } label: {
                            Text("Connect").frame(maxWidth: .infinity, minHeight: 44)
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(address.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || attempt != nil)
                        .accessibilityIdentifier("connection.connect")
                    }
                } else {
                    Button {
                        manualEntry = true
                        scanPaused = true
                        addressFocused = true
                    } label: {
                        Label("Enter Address Instead", systemImage: "keyboard")
                            .frame(maxWidth: .infinity, minHeight: 44)
                    }
                    .buttonStyle(.bordered)
                    .disabled(attempt != nil)
                    .accessibilityIdentifier("connection.manualEntry")
                }
            }
            .padding(24)
            .frame(maxWidth: 560)
            .frame(maxWidth: .infinity)
        }
        // Let the keyboard follow the finger down instead of blocking the scanner and buttons.
        .scrollDismissesKeyboard(.interactively)
        .navigationTitle("NaKube")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: attempt) {
            guard let current = attempt else { return }
            do {
                let contexts = try await DesktopAPI(host: current.host).contexts()
                try Task.checkCancellation()
                guard attempt == current else { return }
                // onConnect swaps the root view and unmounts this one in the
                // same update, so a trigger-based haptic could be dropped;
                // fire it imperatively now that the desktop has answered.
                UINotificationFeedbackGenerator().notificationOccurred(.success)
                onConnect(current.host, contexts)
            } catch {
                guard !Task.isCancelled, attempt == current else { return }
                connectionError = connectionMessage(error)
                attempt = nil
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                cameraPermission = AVCaptureDevice.authorizationStatus(for: .video)
                scannerID = UUID()
            }
        }
        .onDisappear { cancelAttempt() }
        // A scan read is acknowledged lightly; connection success and failure
        // are confirmed only once the desktop actually answers.
        .sensoryFeedback(.selection, trigger: scanRead)
        .sensoryFeedback(.error, trigger: connectionError) { _, new in new != nil }
    }

    @ViewBuilder
    private var scanner: some View {
        if cameraPermission == .restricted {
            cameraRecovery(
                title: "QR Scanning Unavailable",
                message: manualEntry
                    ? "Camera access is restricted on this device. Enter your desktop address below to connect."
                    : "Camera access is restricted on this device. Choose Enter Address Instead to connect."
            )
        } else if attempt != nil || scanPaused {
            ContentUnavailableView {
                Label(attempt == nil ? "Scanner Paused" : "Checking Desktop…", systemImage: "qrcode")
            } description: {
                Text(attempt == nil ? "Scan again or enter your desktop address below." : "Checking the desktop before saving this connection.")
            }
        } else if cameraPermission == .denied {
            cameraRecovery(
                title: "Camera Access Needed",
                message: "Allow camera access in Settings to scan, or enter the desktop address below.",
                action: .settings
            )
        } else if let cameraError {
            cameraRecovery(title: "Camera Unavailable", message: cameraError, action: .retry)
        } else {
            ZStack(alignment: .bottom) {
                QRScannerView(onCode: { code in
                    scanRead += 1
                    submit(code)
                }, onError: { message in
                    cameraPermission = AVCaptureDevice.authorizationStatus(for: .video)
                    cameraError = message
                })
                    .id(scannerID)
                    .accessibilityLabel("Camera scanning for the desktop QR code")
                Text("Point your camera at the desktop QR code")
                    .font(.footnote.weight(.medium))
                    .padding(12)
                    .frame(maxWidth: .infinity)
                    .background(.regularMaterial)
            }
            // Only the live preview is height-constrained; recovery and paused
            // states grow with their text so large type stays readable.
            .frame(height: 280)
        }
    }

    private enum CameraRecoveryAction { case settings, retry }

    private func cameraRecovery(title: String, message: String, action: CameraRecoveryAction? = nil) -> some View {
        VStack(spacing: 12) {
            Image(systemName: "camera").font(.largeTitle).foregroundStyle(.secondary)
            Text(title).font(.headline)
            Text(message).font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center)
            switch action {
            case .settings:
                Button("Open Settings") {
                    guard let url = URL(string: UIApplication.openSettingsURLString) else { return }
                    UIApplication.shared.open(url)
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
            case .retry:
                Button("Retry Camera") {
                    cameraError = nil
                    cameraPermission = AVCaptureDevice.authorizationStatus(for: .video)
                    scannerID = UUID()
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
            case nil:
                EmptyView()
            }
        }
        .padding()
    }

    private func submit(_ value: String) {
        guard attempt == nil else { return }
        onAttempt()
        addressFocused = false
        scanPaused = true
        connectionError = nil
        guard let host = tailscaleHost(from: value) else {
            connectionError = RemoteError.invalidHost.localizedDescription
            return
        }
        address = host
        attempt = ConnectionAttempt(host: host)
    }

    private func cancelAttempt() {
        attempt = nil
        scanPaused = true
    }

    private func resumeScanning() {
        connectionError = nil
        cameraError = nil
        cameraPermission = AVCaptureDevice.authorizationStatus(for: .video)
        manualEntry = false
        addressFocused = false
        scannerID = UUID()
        scanPaused = false
    }
}
