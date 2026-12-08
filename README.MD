# NaKube

A native desktop app for one Kubernetes context.

The window is native, so it stays fast. The interface is quiet: clear type, calm color, and room to work.

`github.com/dacsang97/nakube` · `io.gnas.nakube`

## Develop

Go 1.27.3 or newer.

```sh
go tool mygo dev
```

Quit the window, or press Ctrl+C. `go tool mygo dev` sets `TERM`, so the login-shell import is skipped. A graphical launch runs that import in the background and does not wait for the first frame.

```sh
go test ./...
```

Tests need no cluster and no display. A missing kubeconfig is not a failure.

## Editor

One tab per screen. A click opens a preview and replaces the previous one. A double click pins it. A drag reorders the strip. Logs, a shell, and YAML open beside the list. The context rail switches clusters without leaving the current screen; expand it to show context names, with provider details added when short names collide. Namespace-scoped list tabs keep their own namespace filter; their Command/Ctrl-P palette can switch to one namespace or back to All namespaces. Workloads combines live health summaries, readiness charts, per-kind status rails, search, filters, and a sortable inventory. Nodes, Namespaces, Events, generic Kubernetes resources, and Argo resource lists open selected-row details and actions in the shared right shell panel. Closing the last tab returns to Overview.

| | macOS | Elsewhere |
|---|---|---|
| Toggle context rail | Command-Shift-E | Ctrl-Shift-E |
| Close | Command-W | Ctrl-W |
| Previous / next | Command-Option-Left / Right | Ctrl-PageDown / Ctrl-PageUp |
| Jump | Command-1–8, Command-9 last | Ctrl-1–8, Ctrl-9 last |
| Namespace palette | Command-P | Ctrl-P |

## Settings

**Catalog** always loads the built-in kubeconfig directory and can sync additional kubeconfig files or folders. **Paste kubeconfig** validates YAML before storing it as a private `0600` file; synced sources can be removed without deleting the original file or folder.

## Pods

The Pods list shows these columns: Name, Namespace, Containers, CPU, Memory, Restarts, Controlled By, Node, QoS, Age, and Status. Each column but Containers sorts. CPU and memory come from metrics-server every 15 seconds while the list is shown, and read N/A when it has no sample. Status uses the conventional synthesized pod status. Controlled By and Node open their Workloads or Nodes row in a pinned tab; an owner of another kind, as a custom resource, is plain text.

CPU usage is displayed in decimal cores, without a suffix in table cells: for example, 184 millicores is `0.184`.

Owner and Node links support Tab focus and Enter or Space activation, with a visible focus outline and at least a 40×40 desktop hit area. Container indicators wrap within their column rather than hiding additional containers. Loading uses the same table columns and horizontal scrolling as the inventory.

Pod details list each regular and init container's environment in manifest order, including plain values, all `valueFrom` references, and `envFrom` sources without resolving Secret data. For Pods owned by a Deployment, StatefulSet, DaemonSet, or CronJob (including ReplicaSet and Job ownership chains), the drawer can add plain values directly and edit or remove existing entries on the owning pod template, triggering the normal rollout. Standalone Pods stay read-only because Kubernetes does not allow changing their live environment.

## Overview

**Usage over time** plots the chosen node role's CPU or memory in cores or GiB, with a dashed line at its current allocatable. A gap in the readings is a gap in the line, and point or use the arrow keys for a time and value. **Capacity** puts usage, requests, and configured limits on one scale against the same allocatable marker: what is past it is drawn past it, and limits above allocatable are labelled overcommitted, which is not memory pressure. Pods count active pods bound to those nodes against allocatable slots, with Pending pods no node has taken shown apart. The chart sits beside Capacity from 900 px of content width and above it below that. The time range moves only the chart: the current readings are the latest poll, and show a dash unless every node of the role reported.

The chart's history is the metrics-server readings this window has taken, so it starts when the window opened; the line says how much of the range it covers. For 15m, 1h, and 24h it asks Prometheus first, through the same service and **Settings → Metrics** override as Pod metrics, for the kubelet's `node_cpu_usage_seconds_total` and `node_memory_working_set_bytes` with a `node` label equal to the Kubernetes node name, one cluster per service. A line is drawn only where every node of the role has exactly one reading, and the chart says which source it shows; when Prometheus has nothing usable it shows the metrics-server history whole, with the reason. It never joins the two. Readings from before a node of the role existed are left out.

## Metrics

A pod's details open on a Metrics block: CPU, memory, network, and filesystem over 1h, 6h, 24h, or 7d, about 60 bars per range. Point at a bar, or use the arrow keys, for its values.

The metric tabs support arrow keys, Home, and End, and wrap below the range selector in narrow panels. Filesystem usage (bytes) and read/write throughput (bytes/s) use separate charts and axes, so capacity and rates are never compared as the same unit.

Data comes from Prometheus through the API server's service proxy, so the account needs `services/proxy`. The app looks for `prometheus-operated`, `kube-prometheus-stack-prometheus`, `prometheus-kube-prometheus-prometheus`, `prometheus-server`, and `prometheus`, with the `monitoring` namespace first. **Settings → Metrics** can name another service, as `namespace/service:port`, for each context. Usage is cAdvisor with its `container` label. Request and limit lines come from kube-state-metrics, and are left out when it is not installed. The chart fetches again every minute while it is shown.

## Checks

CI runs these on pull requests and on `main`. They do not package the app.

```sh
make fmt-check
make vet
make test
make lint
```

## Phone

Open **Settings → Na Kube Mobile** on the desktop. A phone that has never connected opens directly into the QR scanner; scan the desktop code to connect. Both devices must be signed in to the same Tailscale tailnet and MagicDNS must be enabled. The QR transfers only the desktop MagicDNS name and fixed port; the phone calls `http://<name>:47623` on the tailnet. Cleartext HTTP is allowed only for `ts.net`.

After a successful connection, the phone opens the context catalog on subsequent launches. Choose a context to open the Cluster and Workloads areas. Cluster contains Overview, Nodes, Namespaces, Events, Leases, and process-owned Port-forwards. Workloads contains the aggregate inventory plus Pods, Deployments, ReplicaSets, DaemonSets, StatefulSets, Jobs, and CronJobs. Every list is searchable, opens a native detail screen, and supports pull to refresh. Pods additionally expose live container logs, confirmed restart for controller-owned pods, and confirmed delete. Reading or mutating the chosen context on the phone does not switch the desktop context or overwrite its persisted selection. Missing metrics-server is shown as unavailable, not zero. Port-forwards are read-only on iPhone, remain owned by the desktop process, and are stopped when the desktop switches context.

The phone catalog uses `GET /v1/contexts` (credential-free name, cluster, and current fields). Context-scoped Cluster screens use `/v1/cluster/{overview|nodes|namespaces|events|leases}?context=<name>`. Workload inventory uses `GET /v1/workloads[/{resource}]?context=<name>`; pod logs, restart, and delete are nested below `/v1/workloads/pods/{namespace}/{name}` and carry the same context query. `GET /v1/port-forwards` returns the desktop process's active forwards for its current context. Legacy top-level `/v1/overview` and `/v1/pods` routes are not served.

The overview's numeric `charts` payload drives native CPU/memory utilization bars and node/pod health charts. Usage is compared with allocatable capacity; percentages above 100% remain visible. An absent or partial node-metrics response is unavailable, not zero. Loading shows layout-matched skeletons that respect Reduce Motion; no synthetic history is plotted.

To run the iOS app on an iPhone, open `ios/NakubeRemote/NakubeRemote.xcodeproj`, select the `NakubeRemote` target, and keep **Signing & Capabilities → Automatically manage signing** enabled. Select your Apple development team and the connected iPhone, then Run. Debug and Release use automatic signing; do not disable `CODE_SIGNING_ALLOWED` or `CODE_SIGNING_REQUIRED` for device builds.

### iOS source layout

The iOS app uses a responsibility-based layout under `ios/NakubeRemote/NakubeRemote`:

- `ContentView.swift` composes onboarding or contexts home; it does not own networking or persistence.
- `Core/AppConnectionStore.swift` owns the verified desktop connection, legacy-address migration, and navigation reset identity. `Core/DesktopAddress.swift` validates QR/manual MagicDNS addresses.
- `Models/` contains API response values. `Services/` owns HTTP requests, decoding, context-identity validation, and connection error messages. `DesktopAPI` accepts a `URLSession` for isolated verification.
- `Views/Connection/`, `Views/Contexts/`, `Views/Cluster/`, `Views/Overview/`, and `Views/Workloads/` own feature UI and view-scoped tasks. Shared UI lives in `Views/Components/`; capture lifecycle and the serial camera queue are isolated in `Views/Connection/Scanner/`.

Xcode 16+ automatically includes Swift files through a filesystem-synchronized app group. Add files inside the app source directory without hand-editing build-file entries. `Info.plist` is explicitly excluded from automatic resource membership.

## Release

Release Please manages separate desktop `desktop-v…` and iOS `ios-v…` release lanes. Desktop releases are built, signed, uploaded, and published directly as GitHub Release assets; no object storage is involved. Packaged desktop builds check those releases for signed updates in the background. `scripts/release.sh` is the local release-build entry point and requires the update signing key, with macOS signing credentials added for macOS artifacts.

For the shared Release Please flow and token setup, see [`docs/release-automation.md`](docs/release-automation.md). For the required desktop GitHub environment, Apple credentials, update key, and release validation, see [`docs/desktop-release.md`](docs/desktop-release.md). For iOS releases, build-only source tags, Swift checks, and the Xcode Cloud tag-trigger setup, see [`docs/ios-release.md`](docs/ios-release.md).

## MCP

```sh
nakube mcp
```

Stdio only. It reads the context file written by desktop `Use`, or kubeconfig `current-context` when that file is absent. It can list, get, stream logs, and exec. It cannot apply, delete, or scale.
