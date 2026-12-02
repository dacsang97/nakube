# nakube → Lens parity plan

Status: analysis of the working tree on 2026-12-01, uncommitted changes included (see §4.4).
Scope rule: live testing only against kube context `orbstack`. Nothing in this plan may touch another context.

nakube is a native desktop app (mygo UI, `cmd/nakube/main.go` → `desktop.New(cluster.NewSession())`), not a terminal TUI. Packages:

| Package | Role |
|---|---|
| `internal/cluster` | `Session`, the only Kubernetes client (clientset, dynamic, REST mapper, informers, helm action config). No UI imports. |
| `internal/desktop` | `App` window state, routing/tabs, screens, actions, the adapter over `Session`. |
| `internal/views/*` | Pure renderers and row models (`resource`, `workloads`, `nodes`, `namespaces`, `events`, `helm`, `manifest`, `logs`, `term`, `overview`, `argo`, `catalog`, `settings`). |
| `internal/ui` (imported as `kit`) | Shared widgets: `Fact`, `Detail`, `Group`, `Chips`, `Tone`, `Panel`, `Selection`, `Place`. |
| `internal/mcp`, `internal/remote`, `desktop/phone.go` | MCP stdio server and phone listener. Both are adapters over `Session`. Out of scope, but they constrain which `Session` signatures may change (§3.1). |

---

## 1. Current-state inventory (verified in code)

### 1.1 Catalog and context management
- **Contexts**: `Session.Contexts()` and `Session.ContextInfos()` (`cluster/session.go`) list contexts with server URLs that have credentials stripped (`publicServer`). `Session.Use(ctx, name)` swaps clients, stops the informers, and writes the selected name to the state file (`StatePath()` = `UserConfigDir/nakube/context`, which the MCP process reads). `Session.Open` restores from that file, falling back to kubeconfig current-context.
- **Kubeconfig sources**: `cluster/catalog.go` provides `SyncKubeDir`, `AddKubeconfigPath`, `ImportKubeconfig(dir, body)` for pasted YAML, `ExtraKubeconfigs`, and `rebuildRulesLocked`. `desktop/rail.go` provides `drawCatalog`, `addCatalogPath`, `importPaste`, `togglePin`, `startCatalogWatch` (a `mygo.WatchFiles` watcher on `~/.kube`), `syncCatalogIfDue` (throttled to 1 s), and `saveCatalog`/`readCatalog` for pins and extra files. The renderer is `views/catalog/view.go`.
- **Hotbar equivalent**: pinned contexts appear as letter buttons in the activity bar (`desktop/shell.go` `drawActivityBar` → `pinButton` → `switchContext`).
- **Context switch**: `App.switchContext` → `Session.Use`, then `startWatch`, `refreshMetrics`, and `loadList(selected)`.
- **Shell env**: `cluster/shellenv.go` `ImportShellEnv` and `PreparePath` let exec credential plugins work when the app is launched from Finder.

### 1.2 Namespace handling
- Namespaces are watched (`WatchedKinds` includes `Namespace`). `desktop/inspect.go` `drawNamespaces` → `views/namespaces` `Build`/`Draw` provide a searchable list, filters All/Active/Terminating, label chips, and a detail panel with finalizers.
- `Session.Namespace()` is the kubeconfig default namespace. It is used only by `HelmList`.
- **There is no global namespace selector.** Every list is cluster-wide: `ListGeneric(ctx, gvr, "")` is always called with `""`, and informers are cluster-wide.
- Delete of a namespace works through the generic header action (`resource.Actions` default `yaml, delete`).

### 1.3 Resource listing: which kinds and how

| Sidebar ids (`desktop/sidebar.go` `Sections`) | Data path | Columns |
|---|---|---|
| `overview` | informers + `Usage` → `views/overview` | Pulse-style dashboard |
| `nodes`, `namespaces`, `events` | informers → `inspectScreen` → `desktop/inspect.go` → `views/nodes`, `views/namespaces`, `views/events` | rich, searchable, sortable, filterable |
| `workloads` | informers (`App.workloadObjects`, folded by `foldWorkload`) → `drawWorkloads` → `views/workloads` | Kind/Namespace/Name/Status/Ready/Age, status filter |
| `pods` | informer (`App.pods`) → `liveRowsLocked("pods")` → `podTable` | Namespace, Name, Phase, Ready, CPU, Memory (CPU and Memory are uncommitted) |
| `port-forwards` | in-process `App.forwards` → `forwardTable` | Namespace, Pod, Local, Remote |
| `deployments replicasets daemonsets statefulsets jobs cronjobs` | **one-shot** `fetchList` → `workloadKind(id)` → `genericRows` → `Session.ListGeneric` | Namespace, Name, Age only |
| `GenericKinds()` in `desktop/generic.go` (33 ids: leases, services, ingresses, endpointslices, networkpolicies, ingressclasses, configmaps, secrets, HPAs, limitranges, resourcequotas, PDBs, PVs, PVCs, volumeattachments, storageclasses, csidrivers, csinodes, serviceaccounts, roles, rolebindings, clusterroles, clusterrolebindings, crds, priorityclasses, runtimeclasses, 4 admission kinds) | one-shot `fetchList` → `LookupKind` → `ListGeneric` | Namespace, Name, Age only. NotFound shows the notice "CRD is not installed" |
| `helm` | one-shot `Session.HelmList` → `helmRows` | Namespace, Name, Chart, Revision, Status |
| `istio-*` (8) | one-shot `istioRows` (tries v1 then v1beta1) | generic |
| `argo*` (6) | `desktop/argo.go` `loadArgo` / `loadArgoDashboard` → `cluster/argo_read.go` | rich (separate feature, already well covered) |

- `liveRowsLocked` returns `nil, nil` for `"workloads"`. That is harmless because `drawMain` routes `workloads` to `drawWorkloads` before `drawList`, but the six per-kind controller screens do **not** use the informer data the app already holds. They use a one-shot list instead.
- One-shot lists refresh only on tab open (`showScreen` → `loadList`), after a confirmed action (`applyConfirm` → `loadList`), after a context switch, or after a helm upgrade. **There is no live refresh and no refresh button.**
- `resource.Draw` (`views/resource/view.go`) is the generic table. It has no search box and no namespace filter.

### 1.4 Pods
- **List**: `podTable(a.pods, podUsageMap(a.usage))` in `desktop/browse.go`, sorted by namespace and name. Ready text comes from `readyCount`. There is no Restarts, Node, Age, QoS, Controlled-by, or status reason (only `Status.Phase`).
- **Detail panel**: `resource.Detail` facts from cells plus `drawPodContainers` (`desktop/containers.go`, uncommitted). Each container row shows a ready dot, name (image as tooltip), state (`containerState`: running / completed / terminated:reason / waiting:reason), restart count, and **Logs** and **Shell** buttons per container. Init containers are listed separately. `podFor` reads from the informer map.
- **Logs**: `openLogs(ns, pod, container)` (`desktop/screens.go`) → `Session.StreamLogs(ctx, ns, pod, container, follow=true, tail=200, onBatch)` (`cluster/logs.go`; batches every 60 ms or 256 lines). Rendered by `views/logs` with a regex filter (`desktop/logs.go` `FilterLines`) and a follow toggle. **Missing**: previous container, timestamps, since, download, and a container picker on the row action (row "logs" passes `""`). `Session.FanoutLogs(ctx, ns, selector, …)` exists but nothing in desktop calls it.
- **Exec**: `openExec` → `Session.Exec(ctx, ns, pod, container, []string{"/bin/sh"})` (`cluster/exec.go`; WebSocket with SPDY fallback, TTY, resize queue) → `mygo/plugins/terminal`. The command is hardcoded to `/bin/sh` with no bash fallback.
- **Port-forward**: `startForward` → `Session.PortForward(ctx, ns, pod, local, remote)` (`cluster/portforward.go`). For Services, `Session.ReadyPod` picks a ready endpoint pod through EndpointSlices, but the **remote port is used verbatim**: service port is not mapped to targetPort. Forwards are listed in `port-forwards` and stopped with `stopForward`.
- **Metrics**: `PodUsage` in `Usage.Pods` (uncommitted `cluster/metrics.go` `podUsage`) feeds the CPU/Memory cells. A missing sample shows `—` (`podUsageCells`).
- **Delete**: generic confirm → `Session.Delete`. **Missing**: evict, force delete.

### 1.5 Workloads
- **Overview**: `views/workloads` `Build`/`Draw`/`Detail` cover status per kind (`Status` enum Healthy/Active/Succeeded/Scheduled/Suspended/Failed/Unknown), Ready/Desired, and age. The detail panel shows only the Overview and Capacity facts: no pods, conditions, selector, images, events, or replica sets.
- **Per-kind screens**: one-shot generic lists, as described in §1.3.
- **Actions** (`views/resource` `Actions`): Deployment, StatefulSet, and ReplicaSet get yaml/scale/restart/delete. DaemonSet gets yaml/restart/delete. Job and CronJob get yaml/delete only.
  - `Session.Scale` (`cluster/mutate.go`) uses the typed scale subresource for Deployment, StatefulSet, and ReplicaSet.
  - `Session.Restart` patches the `kubectl.kubernetes.io/restartedAt` annotation through a strategic-merge patch for Deployment, StatefulSet, and DaemonSet. It rejects Pod.
  - **Missing**: CronJob trigger, suspend, and resume; job logs; rollout status.

### 1.6 Nodes
- `views/nodes`: status, roles, CPU/Memory bars from `nodeSamples(a.usage)` (with `CPUKnown`/`MemKnown` flags), version, condition chips, taints, age. Detail shows addresses, system info, capacity/allocatable, and condition messages. `Node.Spec.Unschedulable` is displayed as a condition.
- **Missing**: cordon/uncordon, drain, pods on the node, node events, node shell.

### 1.7 Events
- Watched cluster-wide. `views/events` shows type, reason, object, message, namespace, source, count, and age, sorted newest first by default (`prepareInspect`) and searchable. The overview shows warnings (`overview.From`).
- **Missing**: an events section inside an object's detail, and click-through from an event to its involved object. Both can be built in desktop from `App.events` without new cluster APIs.

### 1.8 ConfigMaps and Secrets
- Only the generic Namespace/Name/Age list. `GenericRow` never carries data (enforced by `TestGenericRowHasNoSecretFields` and `TestListGenericOmitsSecretData`), but `ListGeneric` still downloads full Secret objects into memory before it drops them.
- **YAML view**: `openYAML` → `Session.GetYAML` (`sanitizedYAML` strips managedFields, status, uid, resourceVersion, and ownerReferences). For Secrets, `maskSecretYAML` replaces `data:` and `stringData:` values with `"***"` unless `secretReveal` is toggled through `manifest.Page.OnReveal`.
- **Missing**: a key/value view of ConfigMap data, per-key secret reveal, and decoded display.

### 1.9 CRDs and custom resources
- `crds` is a generic list of `customresourcedefinitions` with name and age only.
- Custom resource **instances** exist only for hardcoded Argo (`cluster/argo_read.go`) and Istio (`cluster.IstioKinds`).
- **Missing**: CRD-driven sidebar entries, instance lists with `additionalPrinterColumns`, and a grouped CRD view.

### 1.10 YAML view, edit, and apply
- `drawYAML` → `views/manifest`, then **Dry run** → `dryRunYAML` → `Session.DryRunApply(ctx, body)`. This is a server-side apply with `DryRun=All`, `Force=true`, and field manager `nakube`, and it returns `ApplyPreview{Identity, Action create|update, Live, Predicted}`. The result is shown as a diff (`editor.DiffState`). **Confirm** → `ConfirmYAML` → `applyYAML` → `Session.Apply(ctx, id, body)`, which refuses on identity mismatch (`identityMatches`).
- **Defects to fix in stage B**:
  1. `drawYAML`'s `OnConfirm` calls `ConfirmYAML(…, a.applyYAML)` **synchronously on the UI thread and discards the error** (`_ =`). A failed apply looks like a success.
  2. Applying a **masked** Secret would send `"***"` as data.
- **Missing**: create from blank or template, multi-document apply, and a default namespace for namespaced objects whose YAML omits `metadata.namespace`. `DryRunApply` calls `resourceFor(dyn, gvr, "")`, which issues a cluster-scoped request.

### 1.11 Describe
- **Missing entirely.** `k8s.io/kubectl v0.37.1` is already in `go.mod` (indirect, via helm) and its `pkg/describe` and `pkg/drain` packages are in the module cache.

### 1.12 Scale, restart, delete, and edit actions
- The confirm flow lives in `desktop/app.go` and `desktop/browse.go`:
  - `resource.Actions(kind)` decides the buttons. `HeaderActions` puts yaml and delete/uninstall in the detail header; `BodyActions` puts the rest in the body.
  - Clicks route `runAction` → `ask` → `Confirm{Kind, Namespace, Name, Action, GVR, Replicas, Revision…}`, which captures identity when the dialog opens.
  - `confirmDialog` → `applyConfirm` → `runConfirmed` in a goroutine, then `loadList(selected)`.
- `Session.Delete(ctx, Identity)` has no propagation, grace, or force options. The Argo delete is separate (`DeleteArgo` with cascade).

### 1.13 Helm (`cluster/helm.go`, `desktop/screens.go` `drawHelm`/`runHelm`/`openHelmUpgrade`, `views/helm`)
- `HelmList` lists all namespaces including all statuses.
- `HelmInstall` and `HelmUpgrade` take a `HelmRequest{Namespace, Release, Chart, Version, Values, CreateNamespace, Wait, Atomic, TimeoutSeconds, DryRun, ResetValues}`.
  - **Dry-run is a client-only local render** (`renderLocal`: `ClientOnly=true`). It never calls the write path (test seam `helmMutate`, tests `TestHelmDryRunDoesNotInstall` and `TestHelmUpgradeDryRunDoesNotWrite`).
  - The UI requires a dry-run before Install or Upgrade is enabled (`Form.Dry`).
- `HelmValues` returns user values as YAML (uncommitted) and prefills the upgrade form (`openHelmUpgrade`).
- `HelmRollback(ns, name, revision)`: the revision is typed into a text box. There is no history list.
- `HelmUninstall`.
- `loadChart(ref)` handles **local paths only** (plus a `testdata/charts` fallback). `HelmRepoAdd`, `HelmRepoRemove`, and `HelmSearch` exist but have **no callers**.
- **Bug in the uncommitted upgrade flow**: `openHelmUpgrade` sets `helmChart = ""` and `loadChart("")` fails with "chart is required". Upgrading a release in place therefore needs the release's own chart (stage A, item A9).
- The upgrade diff is `Old=""` against `New=manifest`, not against the deployed manifest.

### 1.14 metrics-server usage
- `Session.Usage` (`cluster/metrics.go`) lists node metrics and pod metrics. `Available=false` when `MetricsAPIMissing`. A pod-metrics failure keeps node usage and leaves `Pods` nil.
- `App.refreshMetrics` polls every 15 s with a 12 s timeout. `noteUsage` appends `overview.Sample` only when available. Consumers are the overview charts, the node bars, and the pod CPU/Memory cells.
- `switchContext` starts **another** `refreshMetrics(context.Background())` loop without cancelling the previous one. Each context switch leaks a poller (§4.5).

### 1.15 Search, keyboard, and UX model
- **Sidebar search**: `menuQuery` → `menuItems`.
- **Per-list search and filter**: present on nodes, namespaces, events, and workloads (`listQuery`, `listFilter`, `listSort`, `listColumns` per tab). Not present on generic lists.
- **Tabs** (`desktop/tabs.go`, `tabbar.go`, `tabstate.go`): ephemeral and pinned screen tabs, one editor tab per screen, and detail tabs for logs/exec/yaml (`openDetail`, keyed by kind/namespace/name). Per-tab state lives in `tabBody` and moves through `saveInto`/`loadFrom`.
- **Keyboard** (`tabKeys`): Cmd+W closes a tab, Cmd+Alt+←/→ (Ctrl+PgUp/PgDn elsewhere) switches tabs, Cmd+1…9 jumps to a tab. There is no command palette and no list keyboard actions beyond table navigation.
- **Shared right detail panel** (`desktop/shell.go` `drawDetailPanel`, `offerDetailPanel`): copy name, Edit (yaml), Remove (delete/uninstall), close.
- Theme: light/dark/system (`desktop/theme.go`, `views/settings`).

### 1.16 Watch and informer machinery (reused by the plan)
- `Session.Watch(ctx, handler)` (`cluster/watch.go`) runs one `SharedInformerFactory` with resync 0 and `WithTransform(stripManagedFields)` over `WatchedKinds` (Pod, Node, Namespace, Event, Deployment, ReplicaSet, DaemonSet, StatefulSet, Job, CronJob). Secrets, ConfigMaps, and Services are **not** watched.
- `emit` deep-copies each object and drops stale callbacks by `watchGen`. `stopWatchLocked` runs on `Use` and on every `Watch`.
- `Synced()` and `KindSynced(kind)` report readiness.
- In desktop, `startWatch` resets the maps, `onWatch` → `fold`/`foldWorkload` runs under `a.mu`, and `invalidate()` coalesces redraws. `settleWatch` marks the screen listed after initial sync or a 12 s deadline. `kindReady` is a heuristic.

---

## 2. Gap matrix vs Lens

Status values: **D** = done, **P** = partial, **M** = missing. Priority: **P0** core CRUD, workloads, events, config/secrets, YAML edit/apply, scale/restart/delete. **P1** node detail and ops, CRDs, describe, live refresh, RBAC. **P2** nice-to-have. **OOS** = out of scope, not counted.
"A#" and "B#" refer to the stage items in §3.

### 2.1 Catalog and contexts
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| C1 | List kubeconfig contexts | D | – | `ContextInfos`, `views/catalog` |
| C2 | Add kubeconfig file/folder/paste, auto-sync `~/.kube` | D | – | `catalog.go`, `rail.go` |
| C3 | Switch cluster | D | – | `switchContext` |
| C4 | Hotbar (pinned clusters) | P | P2 | Pins exist in the activity bar. Reorder and remove-from-catalog are missing. Desktop only (`rail.go`, `shell.go`). |
| C5 | Per-cluster settings (default namespace, accessible namespaces) | M | P2 | Desktop catalog state (`catalogState`): per-context `defaultNamespace`, used to seed B2's namespace filter |
| C6 | Remove a context or file from the catalog | M | P2 | `rail.go`: drop from `catalogFiles`, then `saveCatalog` (no cluster change) |

### 2.2 Namespaces
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| N1 | Namespace list, status, labels, search | D | – | `views/namespaces` |
| N2 | Delete namespace | D | – | generic delete confirm |
| N3 | Global namespace selector (multi-select) for every list | M | P0 | B2: `App.nsFilter []string` (per window, persisted per context). Informer-backed screens filter client-side. One-shot and table lists call `ListTable(ctx, gvr, ns)` once per selected namespace when exactly one is chosen, otherwise list cluster-wide and filter. |
| N4 | Create namespace | M | P0 | B6 "Create" template `Namespace` → existing `DryRunApply`/`Apply` (cluster-scoped, so no A10 defaulting needed) |

### 2.3 Overview and metrics
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| O1 | Cluster overview (CPU/memory/pods, warnings) | D | – | `views/overview` |
| O2 | Node CPU/memory usage | D | – | `nodeSamples`, `views/nodes` |
| O3 | Pod CPU/memory in list and detail, per container | P | P1 | Cells are done (uncommitted). A11 adds `PodUsage.Containers`. B4 shows usage in container rows. |
| O4 | Metric history charts per pod/workload | M | P2 | B: keep a per-pod ring buffer from `noteUsage`, rendered with `kit` series |

### 2.4 Nodes
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| ND1 | Node list with usage, conditions, taints | D | – | `views/nodes` |
| ND2 | Node detail (addresses, system info, capacity) | D | – | `nodes.detail` |
| ND3 | Pods on node | M | P1 | B4: filter `App.pods` by `Spec.NodeName` in the node detail panel (`inspect.go` `drawNodes`) |
| ND4 | Cordon / uncordon | M | P1 | A5 `Session.Cordon` → `resource.Actions("Node")` adds `cordon`/`uncordon` → confirm → `runConfirmed` |
| ND5 | Drain | M | P1 | A5 `Session.Drain(ctx, node, DrainOptions)`. The confirm dialog shows options. |
| ND6 | Node events in detail | M | P1 | B4: filter `App.events` where `InvolvedObject.Kind=="Node"` |
| – | Node shell (privileged pod) | – | OOS | Creates privileged pods on the host; excluded |

### 2.5 Workloads
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| W1 | Workloads overview | D | – | `views/workloads` |
| W2 | Pods list (status reason, restarts, node, age, QoS, controlled-by) | P | P0 | B3: extend `podTable` columns using `podStatusReason`, restarts sum, `Spec.NodeName`, `ageText`, `Status.QOSClass`, owner kind/name. Keep CPU/Memory `—` semantics. |
| W3 | Pod detail (containers, env, mounts, probes, conditions, tolerations, events) | P | P0 | Containers done. B4 adds sections to `containers.go` or a new `desktop/poddetail.go` from the `podFor` object, plus events from `App.events`. |
| W4 | Deployment/StatefulSet/DaemonSet/ReplicaSet/Job/CronJob lists with kind columns, live | P | P0 | B3: make the six ids live from `App.workloadObjects` (they are already watched). Add `isLive` entries and a `controllerTable(kind)` in a new `desktop/controllers.go` with Lens columns: Deploy Pods/Replicas/Age/Conditions; STS Pods/Replicas; DS Desired/Current/Ready/NodeSelector; RS Desired/Current/Ready; Job Completions/Conditions; CronJob Schedule/Suspend/Active/LastSchedule. |
| W5 | Workload detail (pods, selector, images, conditions, replica sets, events) | P | P0 | B4: build from the informer objects. Pods come from owner refs (Deployment→RS→Pod through `workloadObjects`). Events come from `App.events`. |
| W6 | Scale | D | – | `Session.Scale` |
| W7 | Restart rollout | D | – | `Session.Restart` |
| W8 | Delete (propagation/force) | D | P1 for options | `Session.Delete`. Options via A4 `DeleteWith`. |
| W9 | CronJob trigger now / suspend / resume | M | P0 | A6 `TriggerCronJob`, `SetCronJobSuspend`. Actions `trigger`, `suspend`, `resume` for kind CronJob. |
| W10 | Job / workload logs | M | P1 | Desktop: `FanoutLogs(ns, "job-name=<n>")` or the workload selector. Logs page tags each line with its pod (`LogLine.Pod` is already colored by `PodColor`). |
| W11 | Evict pod | M | P1 | A7 `Session.EvictPod`, action `evict` for Pod |

### 2.6 Pod operations
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| PO1 | Logs: follow, tail, search | D | – | `StreamLogs`, `FilterLines` |
| PO2 | Logs per container | D | – | `drawPodContainers` (uncommitted) |
| PO3 | Previous container, timestamps, since, download | M | P1 | A8 `StreamLogsWith(LogOptions)`. B5 adds toggles to `views/logs.Page` and saves through `c.WriteClipboard`/file dialog. |
| PO4 | Shell per container with bash/ash/sh fallback | P | P0 | B5: in `openExec`, use `[]string{"sh","-c","clear; (bash || ash || sh)"}`. Desktop only. |
| PO5 | Port-forward (Pod and Service with port mapping, open in browser) | P | P1 | A7 `ServiceForwardTarget(ctx, ns, svc, port) (pod string, containerPort uint16, err)` resolving targetPort (int or named) against the chosen pod's container ports |
| – | Attach | – | OOS | – |

### 2.7 Config and secrets
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| CS1 | ConfigMap/Secret lists with Keys/Type columns | P | P0 | A1 `ListTable`: the server Table returns Data count and Type. B1 switches generic lists to it. |
| CS2 | ConfigMap data view in detail | M | P0 | A3 `ConfigMapData` → B4 detail section (key → value, copy button) |
| CS3 | Secret per-key reveal (decoded) | P | P0 | A3 `SecretKeys` (names and sizes only) + `SecretValue(key)` on explicit click. B4 renders masked rows with a Reveal button per key. |
| CS4 | Edit ConfigMap/Secret | P | P0 | YAML editor works. B6 refuses Dry run/Apply for a masked Secret ("Reveal values to edit") and applies off the UI thread with the error shown. |
| CS5 | HPA, LimitRange, ResourceQuota, PDB, PriorityClass, RuntimeClass, Lease, webhooks lists | P | P0 | Name/age only today. A1 `ListTable` gives server columns for all of them with no per-kind code. |

### 2.8 Network and storage
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| NS1 | Services, Ingresses, EndpointSlices, NetworkPolicies, IngressClasses lists | P | P0 | A1 `ListTable` (Type/ClusterIP/Ports, Hosts/Address…) |
| NS2 | PV, PVC, StorageClass lists | P | P0 | A1 `ListTable` (Capacity/Status/Claim…) |
| NS3 | Service/Ingress detail (ports, endpoints, rules) | M | P1 | B4: `Describe` (A2) rendered in the panel as the first cut. Later structured detail from `GetObject` (A2). |

### 2.9 Access control
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| AC1 | ServiceAccounts, Roles, Bindings lists | P | P0 | A1 `ListTable` |
| AC2 | RBAC-aware UI (hide or disable forbidden menus and actions) | M | P1 | A12 `CanI` / `CanIAll` with a cache. B1 greys out sidebar items where `list` is denied and hides actions where the verb is denied. |

### 2.10 CRDs and custom resources
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| CR1 | CRD list (group, version, scope) | P | P1 | A1 `ListTable` on CRDs |
| CR2 | Custom resource instances per CRD (dynamic sidebar grouped by API group) | M | P1 | A13 `ListCRDs` → B1 adds a dynamic "Custom Resources" section, screen id `cr/<plural>.<group>` → `ListTable(gvr)` |
| CR3 | `additionalPrinterColumns` | M | P1 | Free once `ListTable` is used, because the server applies printer columns |

### 2.11 Events
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| E1 | Cluster events list, search, warnings | D | – | `views/events` |
| E2 | Per-object events in every detail panel | M | P0 | B4: `eventsFor(kind, ns, name)` over `App.events`, shared helper used by the pod, workload, node, and generic panels |
| E3 | Event → involved object navigation | M | P1 | B4: event detail "Open object" → `showScreen(idForKind)` and select by key (reuse `kit.Place`) |

### 2.12 YAML, create, describe
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| Y1 | View YAML | D | – | `GetYAML` |
| Y2 | Edit + server dry-run diff + apply | P | P0 | B6: async apply with the error surfaced, masked-secret guard, and a "Conflict / ownership" message on 409. A10 defaults the namespace. |
| Y3 | Create resource (blank / templates) | M | P0 | B6: "+" button in the tab bar or a list header → `openYAML(cluster.Identity{})` with a template body. Templates: Namespace, ConfigMap, Secret, Deployment, Service, Job, CronJob, Ingress, PVC. Uses existing `DryRunApply`/`Apply` with an empty identity. |
| Y4 | Multi-document apply | M | P1 | A10 `DryRunApplyAll` / `ApplyAll` |
| Y5 | Describe | M | P1 | A2 `Session.Describe` → B6 detail tab kind `describe` (read-only editor buffer, reusing `openDetail`) |

### 2.13 Helm
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| H1 | Releases list | D | – | `HelmList` |
| H2 | Install from a local chart with values and dry-run | D | – | `HelmInstall` |
| H3 | Install from repositories (browse, search, version) | M | P1 | A9 `HelmRepos`, `HelmRepoUpdate`, `HelmSearchRepos`, and `loadChart` resolving `repo/chart` through `ChartPathOptions.LocateChart`. B7 adds a chart browser in `views/helm`. |
| H4 | Upgrade release | P | P0 | Uncommitted UI. A9 reuses the deployed chart when `Chart==""` and allows a version bump. B7 diffs against `HelmGet(...).Manifest`. |
| H5 | Rollback (pick from history) | P | P0 | A9 `HelmHistory` → B7 history table in the release detail panel with a rollback button per revision (replaces the free-text Revision box) |
| H6 | Uninstall | D | – | `HelmUninstall` |
| H7 | Values view | D | – | `HelmValues` (uncommitted) |
| H8 | Release details (manifest, notes, history, resources) | M | P1 | A9 `HelmGet(ns, name, rev)` → B7 detail panel sections. Resources are parsed from the manifest's kinds and names. |
| H9 | Repository management (add, remove, update) | M | P1 | A9 (redesigned settings-based `HelmRepoAdd`/`HelmRepoRemove`) → B7 settings section |
| H10 | Upgrade dry-run diff vs current | P | P0 | B7: `Old = HelmGet(current).Manifest` |

### 2.14 Live refresh
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| L1 | Live updates for core kinds | D | – | `Session.Watch` |
| L2 | Live updates for every other list | M | P1 | A14 `WatchResource` (metadata-only informer) → B1 debounced (300 ms) background re-fetch that keeps existing rows (no skeleton flash) |
| L3 | Manual refresh | M | P1 | B1: refresh button in the `resource.List` header → `loadList(id)` |

### 2.15 Search and UX
| # | Lens feature | Status | Pri | Implementation sketch |
|---|---|---|---|---|
| U1 | Sidebar search | D | – | `menuItems` |
| U2 | List search and filter on inspect screens | D | – | nodes, namespaces, events, workloads |
| U3 | Search on generic and table lists | M | P0 | B1: add `Query *string` to `resource.List` and filter rows by any cell (case-insensitive) in `drawList` |
| U4 | Tabs + keyboard shortcuts | D | – | `tabKeys` |
| U5 | Shared detail panel (copy/edit/remove) | D | – | `drawDetailPanel` |
| U6 | Theme | D | – | settings |
| U7 | Command palette / global resource search (Cmd+K) | M | P2 | B: modal over `SidebarIDs()` plus informer objects by name |

### 2.16 Explicitly out of scope (not counted)
Local terminal dock and multiplexing, the Lens extensions API, connecting to several clusters at once (one `Session` by design: "Session is the only Kubernetes client"), Prometheus metrics provider, Lens Spaces/Teams/telemetry, node shell, attach, hotbar icon customization, kubectl binary management, proxy settings.

### 2.17 Counts

| Area | Done | Partial | Missing |
|---|---|---|---|
| Catalog and contexts | 3 | 1 | 2 |
| Namespaces | 2 | 0 | 2 |
| Overview and metrics | 2 | 1 | 1 |
| Nodes | 2 | 0 | 4 |
| Workloads | 4 | 4 | 3 |
| Pod operations | 2 | 2 | 1 |
| Config and secrets | 0 | 4 | 1 |
| Network and storage | 0 | 2 | 1 |
| Access control | 0 | 1 | 1 |
| CRDs | 0 | 1 | 2 |
| Events | 1 | 0 | 2 |
| YAML, create, describe | 1 | 1 | 3 |
| Helm | 4 | 3 | 3 |
| Live refresh | 1 | 0 | 2 |
| Search and UX | 5 | 0 | 2 |
| **Total (77)** | **27** | **20** | **30** |

The highest-leverage single item is **A1 `ListTable`**. It turns about 40 generic screens (CS1, CS5, NS1, NS2, AC1, CR1, CR3) from name/age into Lens-grade columns with no per-kind code, and it removes the full-Secret download.

---

## 3. Staged plan

### 3.0 File ownership

| Stage | May write | Must not touch |
|---|---|---|
| A | `internal/cluster/**` (including `testdata/`), `go.mod`, `go.sum` | `internal/desktop/**`, `internal/views/**`, `internal/mcp/**`, `cmd/**`, `scripts/**` |
| B | `internal/desktop/**`, `internal/views/**`, `internal/ui/**` | `internal/cluster/**`, `go.mod`/`go.sum` (a needed cluster change goes back to the stage A owner) |
| C | new `*_live_test.go` files in `internal/cluster` and `internal/desktop`, `scripts/orbstack-test.sh` (the `live` branch), `plans/**` | production `.go` files (defects found are filed back to A or B) |

`internal/mcp/**`, `internal/remote/**`, and `cmd/**` are untouched by all stages. Peer `orbstack-harness` may be editing `scripts/orbstack-test.sh`. Coordinate before stage C edits it.

### 3.1 API stability contract for stage A
These existing signatures must stay unchanged, because desktop, phone, and mcp call them:
`ListGeneric`, `GetYAML`, `Exec`, `StreamLogs`, `FanoutLogs`, `PortForward`, `ReadyPod`, `Delete`, `Scale`, `Restart`, `Apply`, `DryRunApply`, `Usage`, `Watch`, `HelmInstall`, `HelmUpgrade`, `HelmList`, `HelmValues`, `HelmRollback`, `HelmUninstall`, and all Argo methods.

- New capability comes in **new** methods. Where an options variant is added (`DeleteWith`, `StreamLogsWith`), the old method becomes a one-line call to the new one with zero options. It stays as the documented common case; it is not a deprecated alias.
- Exception: `HelmRepoAdd`, `HelmRepoRemove`, and `HelmSearch` have no callers anywhere, so A9 may replace them outright.
- Adding fields to existing structs (`PodUsage`, `HelmRequest`) is allowed. Existing fields keep their meaning.

### 3.2 Conventions every new API must follow
Each convention is already enforced by tests or code. Copy the pattern.

1. **No secret data in DTOs.** List DTOs never carry Secret `data`/`stringData` or the `kubectl.kubernetes.io/last-applied-configuration` annotation, which embeds them. Tests assert struct fields (`TestGenericRowHasNoSecretFields`) and fixture leakage (`TestListGenericOmitsSecretData`).
2. **Errors never echo bodies.** No YAML, secret value, or token in an error (`TestApplyRefusesStaleIdentity`, `ReadSelectedContext`, `publicError`).
3. **Missing means `Available=false` or absent, never zero.** See `Usage.Available`, `PodUsage` ("absent, not a zero"), and node `CPUKnown`. Desktop renders `—`.
4. **NotFound of an optional API is a notice, not an error.** The existing notice text is `"CRD is not installed"`. Callers use `apierrors.IsNotFound` or `meta.IsNoMatchError`.
5. **Identity captured at dialog open.** Every mutating method takes a `cluster.Identity` or explicit `(namespace, name)`. It never reads a selection. Apply-like methods refuse a mismatch.
6. **Writes use `FieldManager: "nakube"`** (`fieldManager` const in `mutate.go`).
7. **Dry-run never writes.** Use a test seam like `helmMutate` or fake-client reactors that fail on mutating verbs (`TestDryRunApplyDoesNotMutate`).
8. **Context gating.** Background work started by the Session is dropped after `Use` (`watchGen` in `emit`).
9. **No UI imports in `internal/cluster`.**

### 3.3 Stage A: `internal/cluster/**` (+ `go.mod`/`go.sum`)

**Entry criteria**
- The working tree compiles.
- `go test ./internal/cluster/...` passes.
- The uncommitted diff (§4.4) is committed or explicitly carried. A9 builds on `HelmValues`, A11 on `PodUsage`.

**Unit-test toolbox** (no cluster needed; all are already used in the package)
- `k8s.io/client-go/kubernetes/fake` `NewClientset()` + `PrependReactor` (see `TestScaleDeployment`), wired as `s := &Session{cs: cs}`.
- `k8s.io/client-go/dynamic/fake` `NewSimpleDynamicClient` / `NewSimpleDynamicClientWithCustomListKinds`, wired as `&Session{dyn: dyn}`.
- For raw REST (Table, Describe): `httptest.NewServer` serving JSON, then `cfg := &rest.Config{Host: srv.URL}` and `cs, _ := kubernetes.NewForConfig(cfg)`, wired as `&Session{cfg: cfg, cs: cs, name: "test"}`.
- Kubeconfig isolation: any test touching loading rules must `t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing.yaml"))`. This pattern was added in the uncommitted `catalog_test.go`. The developer kubeconfig contains real EKS contexts.

#### A0. Live-test plumbing
Files: `internal/cluster/session.go`, new `internal/cluster/live_helpers_test.go`.
- `func NewSessionAt(statePath string) *Session` returns `&Session{statePath: statePath}`. Live tests need it so that `Use("orbstack")` does not overwrite the user's `~/Library/Application Support/nakube/context`, which the MCP process reads.
- `live_helpers_test.go` carries `//go:build live` and contains:
  - `liveSession(t)`: skips unless `os.Getenv("NAKUBE_TEST_CONTEXT") == "orbstack"`, then `NewSessionAt(t.TempDir()+"/context").Use(ctx, "orbstack")` and asserts `Current()=="orbstack"`.
  - `liveNamespace(t, s) string`: creates `nakube-test-<8 hex>` with label `nakube.dev/test=true`. `t.Cleanup` deletes it with Foreground propagation and polls until NotFound (60 s cap).
  - `requireTestNamespace(t, ns)`: fatals unless the prefix is `nakube-test-`. Every mutating live call goes through it.
- Unit test: `NewSessionAt` + `Use` against a temp kubeconfig writes the state only to the given path (extend the `TestUseWritesStateAndStopsWatch` pattern).

#### A1. `ListTable`: server-side Table listing
File: new `internal/cluster/table.go`.
```go
type TableColumn struct { Name, Type, Format, Description string; Priority int32 } // Priority>0 = "wide" column
type TableRow struct {
    Name, Namespace string
    Created         time.Time
    Labels          map[string]string
    Owner           string   // "Kind/name" of the controller ownerRef, or ""
    Cells           []string // len == len(Columns); nil cell -> ""
}
type ResourceTable struct { Columns []TableColumn; Rows []TableRow }
func (s *Session) ListTable(ctx context.Context, gvr schema.GroupVersionResource, namespace string) (*ResourceTable, error)
```
- **Request**: GET `/api/v1[/namespaces/{ns}]/{res}` when the group is empty, else `/apis/{g}/{v}[/namespaces/{ns}]/{res}`. Send it through `s.clientset()` → `cs.Discovery().RESTClient().Get().AbsPath(...)`.
  - Header: `Accept: application/json;as=Table;v=v1;g=meta.k8s.io,application/json`.
  - Params: `includeObject=Metadata` (needed for name, namespace, owner) and `limit=500`, following `continue` tokens.
- **Decode**: decode into `metav1.Table`. Decode each `row.Object.Raw` into `metav1.PartialObjectMetadata` and copy **only** name, namespace, creationTimestamp, labels, and the controller ownerRef. Annotations are never copied: `last-applied-configuration` leaks Secret data.
- **Cells**: format each cell with `fmt.Sprint`. Skip the first column if it is `Name` (desktop renders Name itself); document this.
- **Fallback**: if the server returns a non-Table body (old aggregated APIs), fall back to `ListGeneric` and produce columns `[Age]`.
- **Errors**: return NotFound and NoMatch unchanged so callers can show "CRD is not installed".
- **Tests** (httptest):
  - Column and row mapping.
  - Continue-token paging.
  - A Secret fixture carrying `data` and a last-applied annotation must not have the secret string in any `TableRow` field (reflect over the struct plus a string search of `fmt.Sprintf("%#v")`).
  - Core vs group paths.
  - Namespace path.
  - NotFound propagates.

#### A2. `Describe` and `GetObject`
File: new `internal/cluster/describe.go`. Promote `k8s.io/kubectl` to a direct dependency (`go mod tidy`; this may fetch `github.com/fatih/camelcase` and friends, so network is required).
```go
func (s *Session) Describe(ctx context.Context, id Identity) (string, error)
func (s *Session) GetObject(ctx context.Context, id Identity) (*unstructured.Unstructured, error) // managedFields + last-applied stripped; Secret data/stringData removed
```
- **Describe**:
  - Resolve the mapping with `s.mapper` (`meta.RESTMapper`): GVR → `KindFor`, then `RESTMapping(gk, version)`.
  - Pick the describer: `describe.DescriberFor(gk, cfg)`, else `describe.GenericDescriberFor(mapping, cfg)`.
  - Call `d.Describe(id.Namespace, id.Name, describe.DescriberSettings{ShowEvents: true, ChunkSize: 500})`. It takes no ctx, so run it in a goroutine and return `ctx.Err()` if ctx finishes first.
  - The kubectl Secret describer prints byte counts only. Add a test that guarantees this.
- **GetObject** feeds structured detail panels (Service ports, Ingress rules) without re-parsing YAML.
- **Tests**: httptest serving a ConfigMap and an empty EventList. Output contains `Name:` and the data key. A Secret fixture's output contains `bytes` and never the value. `GetObject` on a Secret drops `data`.

#### A3. ConfigMap and Secret data
File: new `internal/cluster/configdata.go`.
```go
type ConfigData struct { Data map[string]string; Binary map[string]int } // Binary: key -> byte length
type SecretKey  struct { Name string; Size int }
type SecretInfo struct { Type string; Keys []SecretKey }             // sorted by Name, no values
func (s *Session) ConfigMapData(ctx context.Context, namespace, name string) (ConfigData, error)
func (s *Session) SecretKeys(ctx context.Context, namespace, name string) (SecretInfo, error)
func (s *Session) SecretValue(ctx context.Context, namespace, name, key string) (string, error) // explicit reveal only
```
- Use the typed clientset.
- `SecretValue` errors with `fmt.Errorf("key %q not found", key)` when the key is missing, and never includes a value.
- Tests (k8s fake):
  - `SecretInfo` has no value fields (reflect).
  - The value is returned only by `SecretValue`.
  - A missing-key error does not contain any other key's value.

#### A4. Delete options
File: `internal/cluster/mutate.go`.
```go
type DeleteOptions struct { Propagation string /* "", "Foreground", "Background", "Orphan" */; GracePeriodSeconds *int64; Force bool }
func (s *Session) DeleteWith(ctx context.Context, id Identity, opts DeleteOptions) error
// Delete(ctx, id) becomes: return s.DeleteWith(ctx, id, DeleteOptions{})
```
- `Force` requires `Kind == "Pod"`, sets grace to 0, and is rejected for other kinds. Validate the propagation value.
- Tests: the dynamic fake reactor captures `DeleteActionImpl.DeleteOptions` and checks the propagation policy and grace period. Force on a non-Pod is rejected.

#### A5. Node cordon and drain
File: new `internal/cluster/nodeops.go`, using `k8s.io/kubectl/pkg/drain`.
```go
type DrainOptions struct {
    Force, IgnoreDaemonSets, DeleteEmptyDirData, DisableEviction, DryRun bool
    GracePeriodSeconds int           // -1 = pod default
    Timeout            time.Duration // 0 = 5m
}
func (s *Session) Cordon(ctx context.Context, node string, unschedulable bool) error
func (s *Session) Drain(ctx context.Context, node string, opts DrainOptions) error
```
- Build `drain.Helper{Ctx: ctx, Client: cs, Out/ErrOut: io.Discard, ...}`.
- `Drain` cordons first, then calls `drain.RunNodeDrain`.
- `DryRun` sets `DryRunStrategy: cmdutil.DryRunServer` (`k8s.io/kubectl/pkg/cmd/util`) and must not cordon for real: pass `DryRunStrategy` to the cordon helper too.
- Tests (k8s fake):
  - Cordon patches `spec.unschedulable`.
  - Drain dry-run issues no eviction or delete without a dry-run option (reactor fails otherwise).
  - DaemonSet pods are skipped with `IgnoreDaemonSets`.
  - Eviction is used by default.

#### A6. CronJob operations
File: new `internal/cluster/cronjob.go`.
```go
func (s *Session) TriggerCronJob(ctx context.Context, namespace, name string) (jobName string, err error)
func (s *Session) SetCronJobSuspend(ctx context.Context, namespace, name string, suspend bool) error
```
- **Trigger**:
  - Get the CronJob and build a Job named `<name>-manual-<unix>`, truncated to 63 characters, from `Spec.JobTemplate`.
  - Copy the template's labels and annotations, and add annotation `cronjob.kubernetes.io/instantiate: manual`.
  - Add a controller ownerRef `batch/v1 CronJob <name> <uid>`.
  - Create with `FieldManager: "nakube"`.
- **Suspend**: merge patch `{"spec":{"suspend":<bool>}}`.
- Tests (k8s fake): the created Job has the ownerRef, the annotation, and the template spec. The suspend patch body is correct.

#### A7. Pod eviction and Service forward target
Files: new `internal/cluster/podops.go`, `internal/cluster/portforward.go`.
```go
func (s *Session) EvictPod(ctx context.Context, namespace, name string) error // policy/v1 Eviction; 429 -> errors.New("eviction blocked by a PodDisruptionBudget")
func (s *Session) ServiceForwardTarget(ctx context.Context, namespace, service string, port int32) (pod string, containerPort uint16, err error)
func ResolveTargetPort(svc *corev1.Service, pod *corev1.Pod, port int32) (uint16, error) // pure: int targetPort, named targetPort, default = port
```
- `ServiceForwardTarget` = `ReadyPod` + get Service + get Pod + `ResolveTargetPort`.
- Tests:
  - Table test for `ResolveTargetPort`: int, named, missing name, port not in the service.
  - Evict sends the eviction subresource (reactor on `create` `pods/eviction`).
  - A 429 maps to the PDB message.

#### A8. Log options
File: `internal/cluster/logs.go`.
```go
type LogOptions struct { Container string; Follow, Previous, Timestamps bool; TailLines, SinceSeconds int64 }
func (s *Session) StreamLogsWith(ctx context.Context, namespace, pod string, opts LogOptions, onBatch func([]string)) error
// StreamLogs(...) becomes a call to StreamLogsWith(LogOptions{Container, Follow, TailLines: tail})
```
- Test: a reactor on the fake clientset can't stream. Split out `podLogOptions(LogOptions) *corev1.PodLogOptions` as a pure function and table-test it: zero tail → nil `TailLines`, previous, timestamps, since.

#### A9. Helm release detail, history, chart reuse, and repositories
Files: `internal/cluster/helm.go` plus new `internal/cluster/helm_repo.go`.
```go
type HelmRevision struct { Revision int; Updated time.Time; Status, Chart, AppVersion, Description string }
type HelmReleaseDetail struct { Revision int; Chart, ChartVersion, AppVersion, Status, Notes, Manifest, Values string }
func (s *Session) HelmHistory(ctx context.Context, namespace, name string) ([]HelmRevision, error) // action.NewHistory; sorted newest first
func (s *Session) HelmGet(ctx context.Context, namespace, name string, revision int) (*HelmReleaseDetail, error) // action.NewGet{Version: revision}; 0 = latest
```
- **`helmApply` change**: when `upgrade && req.Chart == ""`, load the deployed release's chart (`action.NewGet(cfg).Run(req.Release).Chart`) instead of calling `loadChart`. This fixes the uncommitted upgrade flow. The dry-run render then needs a context: it returns `ErrNoContext` when none is open, and still never calls `helmMutate`.
- **`loadChart(ref, version string)`**:
  - Existing path or testdata → `loader.Load`.
  - Otherwise use `(&action.ChartPathOptions{Version: version}).LocateChart(ref, helmSettings())` for `repo/chart` and `https://…tgz`.
  - OCI refs are rejected with "OCI charts are not supported yet" (P2).
- **Repositories** (replaces the caller-less `HelmRepoAdd(name,url,file)`, `HelmRepoRemove`, and `HelmSearch`):
```go
type HelmRepo  struct { Name, URL string }
type HelmChart struct { Repo, Name, Version, AppVersion, Description string }
func helmSettings() *cli.EnvSettings                 // cli.New(); honours HELM_REPOSITORY_CONFIG/HELM_REPOSITORY_CACHE
func HelmRepos() ([]HelmRepo, error)
func HelmRepoAdd(ctx context.Context, name, url string) error   // add + download index
func HelmRepoRemove(name string) error
func HelmRepoUpdate(ctx context.Context, name string) error      // "" = all
func HelmSearchRepos(term string) ([]HelmChart, error)           // latest version per chart from cached indexes; case-insensitive (replace the hand-written containsFold/indexFold with strings.Contains(strings.ToLower...))
```
- **Tests** (no cluster):
  - httptest serves `index.yaml` and `demo-0.1.0.tgz` (package `testdata/charts/demo` in the test with `chartutil.Save`). Set `t.Setenv("HELM_REPOSITORY_CONFIG"/"HELM_REPOSITORY_CACHE", t.TempDir()...)`.
  - Exercise add → update → search finds `demo` → `HelmInstall{Chart:"<repo>/demo", DryRun:true}` renders.
  - Upgrade with an empty chart and no context returns `ErrNoContext` without calling `helmMutate`.
  - History and Get go through `action.Configuration` with `storage.Init(driver.NewMemory())` and `kube fake.PrintingKubeClient`. Build that configuration through a test seam `helmConfigFor func(ns string) (*action.Configuration, error)`, mirroring `helmMutate`.

#### A10. Apply: namespace defaulting and multi-document
File: `internal/cluster/mutate.go` plus new `internal/cluster/apply_multi.go`.
- `resolveGVK` gains a sibling `resolveMapping(gvk) (*meta.RESTMapping, error)`. In `DryRunApply` and `Apply`:
  - If the scope is namespaced and the YAML has no namespace, use `s.Namespace()`, or `"default"` when that is empty.
  - Write the namespace into the JSON body so that SSA and identity match.
  - Cluster-scoped objects with a namespace are rejected.
```go
func SplitDocuments(body string) ([]string, error) // k8s.io/apimachinery/pkg/util/yaml NewDocumentDecoder; skips empty/comment-only docs
func (s *Session) DryRunApplyAll(ctx context.Context, body string) ([]ApplyPreview, error) // stops at first error, error names doc index only
func (s *Session) ApplyAll(ctx context.Context, ids []Identity, body string) (applied int, err error) // len(ids) must equal docs; identity per doc; stops at first failure and reports how many succeeded (never claims all)
```
- Tests:
  - Three-doc split, including `---` comment edge cases.
  - Identity-count mismatch is refused.
  - A namespaced object without a namespace gets the default (dynamic fake reactor inspects the patch namespace).
  - A failure on the second doc returns `applied==1`.
  - No error string contains the document body.

#### A11. Per-container metrics
File: `internal/cluster/metrics.go`.
- Add `type ContainerUsage struct { Name string; CPUMilli, MemoryBytes int64 }` and `PodUsage.Containers []ContainerUsage` (sorted by name), filled in `podUsage`. Pod totals stay as they are.
- Test: split the item → `PodUsage` mapping into a pure `podUsageFrom(metricsv1beta1.PodMetrics)` and test the sums and container order.

#### A12. Access checks
File: new `internal/cluster/access.go`.
```go
type AccessCheck struct { Verb string; GVR schema.GroupVersionResource; Namespace, Subresource string }
func (s *Session) CanI(ctx context.Context, c AccessCheck) (bool, error)
func (s *Session) CanIAll(ctx context.Context, checks []AccessCheck) ([]bool, error) // bounded parallelism (8), cache keyed by context name + check, cleared in openContext
```
- Uses `SelfSubjectAccessReview`. Store the cache on `Session` under `s.mu` and reset it in `openContext`.
- Tests (k8s fake reactor on `create selfsubjectaccessreviews`): allowed and denied cases. The cache avoids a second call. `Use` of another context clears the cache.

#### A13. CRD discovery
File: new `internal/cluster/crd.go`.
```go
type CRDInfo struct { Name, Group, Kind, Plural, Version string /* storage version, else first served */; Namespaced, Established bool; Versions []string; Created time.Time }
func (s *Session) ListCRDs(ctx context.Context) ([]CRDInfo, error) // dynamic list of apiextensions.k8s.io/v1 customresourcedefinitions, parsed from unstructured; sorted by Group, Kind
func (i CRDInfo) GVR() schema.GroupVersionResource
```
- Test: dynamic fake with custom list kinds and two CRD fixtures checks parsing, storage-version selection, and sort order.

#### A14. Live refresh for arbitrary GVRs
File: new `internal/cluster/watch_resource.go`.
```go
// WatchResource calls onChange (coalescing is the caller's job) after the first
// list and on every add/update/delete of gvr in namespace ("" = all).
// It uses a metadata-only informer, so Secret data never enters memory.
// It stops on ctx done, on stop(), or when the session switches context.
func (s *Session) WatchResource(ctx context.Context, gvr schema.GroupVersionResource, namespace string, onChange func()) (stop func(), err error)
```
- Implementation:
  - `metadata.NewForConfig(cfg)` + `metadatainformer.NewFilteredSharedInformerFactory(mc, 0, namespace, nil).ForResource(gvr).Informer()`.
  - `SetTransform` strips managedFields **and** annotations.
  - Add `ctxGen uint64` to `Session`, incremented in `openContext`, plus `resWatches map[uint64]context.CancelFunc`, all cancelled in `openContext`.
  - Callbacks are dropped if `ctxGen` changed.
  - Do **not** reuse `watchGen`: `Watch()` bumps it on every core restart and would kill table watches.
- Tests: `metadatafake.NewSimpleMetadataClient` cannot be injected through `cfg`, so add an unexported seam `newMetadataClient func(*rest.Config) (metadata.Interface, error)`. Verify:
  - A callback fires on add.
  - The stale-generation drop works (mirror `TestEmitDropsStaleGeneration`).
  - Annotations are stripped by the transform.

**Exit criteria (stage A)**
- `go vet ./...`, `gofmt -l .` empty, and `go test -race ./...` all pass (`make test vet fmt-check`) with no cluster.
- `go build ./...` passes, which proves the §3.1 contract held because desktop, mcp, and phone compile unchanged.
- `go test -tags live ./internal/cluster -run Live` with `NAKUBE_TEST_CONTEXT=orbstack` passes an A0 smoke test (namespace create and delete).
- Each A# API is documented in its doc comment with its secret, partial-failure, and dry-run guarantees.

### 3.4 Stage B: `internal/desktop/**` + `internal/views/**`

**Entry criteria**: stage A has merged, so its APIs are importable. Stage B never edits `internal/cluster`.

**Serial pre-step B0** (one writer, small, lands first)
- Move `drawHelm`, `openHelmUpgrade`, and `runHelm` from `desktop/screens.go` into new `desktop/helm.go` (pure move).
- Add every new `App` and `tabBody` field needed by B1–B7, with their `saveInto`/`loadFrom` lines, in `app.go` and `tabstate.go`.
- Fix the metrics-poller leak: add `metricsCancel context.CancelFunc` to `App`. `refreshMetrics` cancels the previous loop and `switchContext` stops passing `context.Background()` blindly.

Then the parallel lanes below run, each owning its listed files exclusively. `app.go` and `tabstate.go` are frozen after B0. **Lane B1 lands last**, because it wires `runAction`, `runConfirmed`, and `resource.Actions` to functions the other lanes export with the names given here.

| Lane | Owns | Items |
|---|---|---|
| B1 lists and actions | `browse.go`, `generic.go`, `sidebar.go`, new `desktop/live.go`, new `desktop/namespace.go`, `views/resource/**` | B1 table lists + search + refresh + live, B2 namespace selector, action wiring |
| B3 controllers | new `desktop/controllers.go` (+ test) | live workload kind tables, pod columns (exports `controllerTable`, `podColumns`) |
| B4 details | `containers.go`, `inspect.go`, new `desktop/detail_*.go`, `views/workloads/**`, `views/nodes/**`, `views/events/**`, `views/namespaces/**` | pod, workload, node, config/secret, and event detail sections |
| B5 terminals | `screens.go` logs/exec parts, `logs.go`, `views/logs/**`, `views/term/**` | log options, shell fallback |
| B6 YAML | `screens.go` yaml parts, `yaml.go`, `views/manifest/**`, new `desktop/describe.go`, new `desktop/templates.go` | async apply, masked guard, create, describe, multi-doc |
| B7 helm | `desktop/helm.go` (after B0), `views/helm/**` | history, rollback picker, detail, repo browser, real diff |

B5 and B6 both touch `screens.go`. Either split it in B0 (logs/exec into `desktop/terminals.go`, yaml into `desktop/yamlscreen.go`) or run B5 and B6 serially. **Recommended: split in B0.**

#### Lane items
- **B1. Table lists** (`browse.go` `fetchList`): replace the `ListGeneric` calls with `ListTable`.
  - Columns are `Namespace`, `Name`, then the server columns with `Priority==0`, with `Age` last.
  - `listRow.Identity` stays as it is today. Keep the `"CRD is not installed"` notice on NotFound/NoMatch.
  - Add `Query *string` and `OnRefresh func()` to `resource.List`.
  - Live refresh: when a table screen is active, `desktop/live.go` holds one `WatchResource` per active tab, keyed by tab id. It is cancelled on tab close, screen change, or context switch. On change it debounces 300 ms, then refreshes in place (rows kept, `listGen` guard reused, no skeleton).
  - Dynamic CRD section: `ListCRDs` after context open, screen id `cr/<plural>.<group>`. `labelFor` and `LookupKind` learn this id form, and `isLive` stays false.
  - RBAC: `CanIAll` with `list` per sidebar GVR after context open, where denied items render muted. Before showing destructive actions, `CanI(verb)` hides the buttons the user cannot use.
  - Action wiring: `runAction`/`runConfirmed` gain `cordon`, `uncordon`, `drain`, `evict`, `trigger`, `suspend`, `resume`, `describe`, and `force-delete`.
  - `resource.Actions`: Node gets `cordon`/`uncordon`/`drain`/`yaml`/`describe`; CronJob gets `trigger`/`suspend`/`resume`/`yaml`/`delete`; Pod gets `evict`; every kind gets `describe`.
- **B2. Namespace selector** (`desktop/namespace.go`): a multi-select chip over `App.namespaces` in each list header. Informer-backed builders (`podTable`, `workloads.Build`, `events.Build`, `controllerTable`) filter by the set. Table lists pass the single namespace to `ListTable` when exactly one is selected, otherwise filter client-side. The selection is persisted per context in the catalog state file.
- **B3. Controller and pod tables**: the six controller ids become `isLive` and build from `workloadObjects` with the columns listed in W4. `podTable` gains Status reason (waiting/terminated reason over phase), Restarts, Node, Age, QoS, and Controlled-by. `placeholderColumns("pods")` is updated to match (it currently lists 4 of the 6 columns).
- **B4. Detail panels**:
  - `eventsFor(kind, ns, name) []*corev1.Event` over `App.events`, rendered as a compact event list in every detail panel.
  - Pod: containers (existing) plus per-container CPU/Memory from `PodUsage.Containers`, env (secretKeyRef shown as a reference, never resolved), mounts, probes, conditions, and tolerations.
  - Workload: pods (owner chain through `workloadObjects`), selector, images, conditions.
  - Node: pods on the node and events.
  - ConfigMap: `ConfigMapData` table.
  - Secret: `SecretKeys` with a per-key Reveal button → `SecretValue` held only in transient tab state and cleared on tab switch.
  - Event: "Open object".
- **B5. Terminals**:
  - Logs page toggles for Previous, Timestamps, and Since (`StreamLogsWith`), a container picker when the row action passes `""` and the pod has more than one container, and Copy all / Save.
  - Exec command `sh -c "clear; (bash || ash || sh)"`.
  - Job and workload logs through `FanoutLogs`.
- **B6. YAML, describe, create**:
  - `OnConfirm` runs `Apply` in a goroutine with the owner/gen guard pattern from `dryRunYAML`, shows the error in `yamlScreen.Err`, and closes only on success.
  - Dry run and Apply are disabled when `Kind=="Secret" && !secretReveal`.
  - Create: templates in `desktop/templates.go`, opened through `openYAML(cluster.Identity{})` with a body. Multi-doc bodies use `DryRunApplyAll`/`ApplyAll`.
  - Describe: detail tab kind `describe` with a read-only buffer.
- **B7. Helm**:
  - Release detail panel: history table (`HelmHistory`) with a Rollback button per revision. This replaces the free-text `rollbackRev` box for Release only.
  - Notes, manifest, and values (`HelmGet`).
  - Upgrade diff `Old = HelmGet(…,0).Manifest`.
  - The upgrade form allows an empty chart, meaning "same chart"; a typed chart or version means a chart change.
  - Chart browser: `HelmSearchRepos` list → install form prefill. Repo add/remove/update lives on the settings page.

**Unit tests (stage B, no cluster)**
- Pattern: `ui.NewTester(a.view or func(c){...}, w, h)` + `tt.Find`/`tt.Texts()`, as in `helm_test.go` and `app_test.go`. Pure row builders get table tests, as in `metrics_test.go` and `containers_test.go`.
- Required:
  1. The `controllerTable` columns per kind, and the `—` cell for unknown values.
  2. Pod status reason precedence.
  3. The namespace filter applied to each builder.
  4. `eventsFor` matching on kind+namespace+name and UID.
  5. Masked Secret blocks Dry run/Apply.
  6. A failed async apply shows the error and leaves the editor open (use a `Session` with no context: calls fail fast, as `TestOpenHelmUpgradePrefillsRelease` already relies on).
  7. The live-table debounce coalesces N changes into 1 fetch (inject a clock or a short interval).
  8. Tab close cancels its `WatchResource` stop func.
  9. The metrics poller is cancelled on context switch.
  10. Every `resource.Actions` id has an `actionLabel` and a `runAction`/`runConfirmed` branch (table test over all kinds).
- Every test that constructs `New(cluster.NewSession())` and may touch kubeconfig sets `HOME` **and** `KUBECONFIG` to temp paths (uncommitted pattern in `TestCatalogPage`).

**Exit criteria (stage B)**: `make fmt-check vet test` passes. The gap-matrix P0 rows are all D, and P1 rows are D or tracked. A manual render check of each new screen at 1440×900 is noted in the journal.

### 3.5 Stage C: live verification against `orbstack` only

**Entry criteria**
- A and B merged. `kubectl config get-contexts -o name` contains `orbstack`, as checked by the existing guard in `scripts/orbstack-test.sh`.
- Facts observed read-only on 2026-12-01: OrbStack k3s `v1.36.5+orb1`, single control-plane node `orbstack`; metrics-server Available; CRDs `addons.k3s.cattle.io` and `etcdsnapshotfiles.k3s.cattle.io`; the current user is cluster-admin; pre-existing workload `default/demo-web` (2 pods, 2/2 containers); no Helm releases.

**Harness**
- `scripts/orbstack-test.sh live` runs `NAKUBE_TEST_CONTEXT=orbstack go test -tags live -race -count=1 ./internal/cluster ./internal/desktop -run Live`. The script already exports `NAKUBE_TEST_CONTEXT`. Replace the placeholder reachability branch.
- Every live test:
  - starts from `liveSession(t)` (A0), which skips if the env var isn't `orbstack` and fatals if `Current()!="orbstack"`;
  - mutates only inside `liveNamespace(t, s)` (`nakube-test-*`, labelled, deleted in `t.Cleanup`);
  - never writes to pre-existing objects (`default/demo-web`, `kube-system/*`, the node).
- Desktop live tests build `a := New(s)` with the pinned session and call `a.loadContexts(); a.startWatch(ctx); a.refreshMetrics(ctx)` directly. They **never call `Bootstrap`**: it runs `ImportShellEnv` and `Session.Open`, which can select a context other than `orbstack`.

**Live test plan**

| Test | Fixture (in `nakube-test-*`) | Asserts |
|---|---|---|
| `TestLiveTableColumns` | ConfigMap, Secret with last-applied, Deployment, Service, PVC | `ListTable` columns non-empty, Secret value absent from every row |
| `TestLiveCRDs` | none (read-only) | `ListCRDs` includes `addons.k3s.cattle.io`, and `ListTable(addons GVR)` succeeds |
| `TestLiveCRDCreateList` | CRD `widgets.nakube-test.dev` (cluster-scoped, created and deleted by the test; the only allowed cluster-scoped write) + 1 CR | printer column appears |
| `TestLiveApplyEditDelete` | YAML ConfigMap without a namespace via `DryRunApplyAll`/`ApplyAll` | defaults to the test namespace only when the Session default namespace is the test namespace. Otherwise the YAML sets the namespace explicitly and the test asserts no object leaked into `default`. Edit → apply → `GetYAML` reflects it → `DeleteWith(Foreground)` |
| `TestLiveScaleRestart` | Deployment `web` (pause image, 1 replica) | `Scale` → 2 ready, `Restart` changes the template annotation, `Describe` contains `Replicas:` |
| `TestLiveCronJob` | CronJob `*/59 * * * *`, suspended | `TriggerCronJob` creates a Job with an ownerRef, `SetCronJobSuspend(false/true)` |
| `TestLiveEvict` | Pod + PDB `minAvailable: 1` | eviction blocked message; without the PDB the evict succeeds |
| `TestLiveDrainDryRun` | none | `Drain(node, {DryRun:true, IgnoreDaemonSets:true})` returns nil. Afterwards the node's `spec.unschedulable` is still false. Real cordon and drain are **forbidden** on the only node. |
| `TestLiveLogsExecForward` | Pod with 2 containers (busybox echo loop) | `StreamLogsWith(container, Timestamps)` lines, `Previous` errors cleanly when there was no restart, `Exec` with the fallback command echoes, `ServiceForwardTarget` resolves a named targetPort and a forward serves one HTTP GET |
| `TestLiveSecrets` | Secret with 2 keys | `SecretKeys` sizes, `SecretValue` decodes, `GetObject` has no data |
| `TestLiveHelm` | chart `testdata/charts/demo` | install (dry-run → real) into the test namespace, then `HelmValues`, `HelmUpgrade{Chart:""}` with new values, `HelmHistory` has length 2, `HelmGet` manifest, `HelmRollback(1)`, `HelmUninstall` |
| `TestLiveWatchResource` | ConfigMap create/update/delete | `onChange` fires 3 or more times, and the stop func ends callbacks |
| `TestLiveRBAC` | ServiceAccount `viewer` + Role (get/list configmaps) + RoleBinding | an impersonated Session (in-package: copy `s.cfg`, set `Impersonate.UserName = "system:serviceaccount:<ns>:viewer"`, rebuild `cs` and `dyn`) shows `CanI(list configmaps, ns)` = true and `CanI(delete configmaps)` = false, and `ListTable(secrets, ns)` returns Forbidden, surfaced as an error, not an empty list |
| `TestLiveMetrics` | none | `Usage.Available` true. Pods in the test namespace appear in `Usage.Pods` within 90 s, or the test skips with a message (metrics lag), and never asserts zero |
| `TestLiveDesktopSmoke` (desktop) | Deployment | the `deployments` screen shows the row live within 10 s, a namespace filter set to the test namespace hides `demo-web`, and the detail panel lists pods and events |

**Exit criteria (stage C)**
- `scripts/orbstack-test.sh` and `scripts/orbstack-test.sh live` are green twice in a row.
- After the run, `kubectl --context orbstack get ns -l nakube.dev/test=true` is empty and `kubectl --context orbstack get crd | grep nakube-test` is empty.
- `default/demo-web` is unchanged: compare `metadata.generation` and `resourceVersion` captured before and after in the script.

---

## 4. Risks

### 4.1 Watch and informer patterns already in use
- **Core informers**: `cluster/watch.go`. One `SharedInformerFactory`, resync 0, managedFields stripped, deep copy before callback, `watchGen` drop. Desktop folds under `a.mu` and coalesces redraws through `invalidate()`. `settleWatch` uses a 12 s deadline, and `kindReady` heuristics decide skeleton vs empty.
- **Rules for new watches**:
  - Never call `Session.Watch` for new kinds. It restarts all core informers and bumps `watchGen`. Use A14 `WatchResource`, which has its own `ctxGen`.
  - Cluster-wide Pod and Event informers already hold every pod and event in memory, twice for pods (`App.pods` and `App.workloadObjects["Pod/…"]`). Adding more cluster-wide typed informers multiplies memory on large clusters. This is why A14 is metadata-only and per-active-tab.
- **Other loops**: the catalog file watcher (`startCatalogWatch`, `mygo.WatchFiles`) and the metrics poller (`refreshMetrics`, 15 s), which leaks on context switch until B0 fixes it.
- **Async UI pattern** to copy for every new background call: capture `owner := a.active` and a generation (`listGen`/`logGen`/`yaml` pointer). Do the work in a goroutine. Re-lock `a.mu`, drop if `a.bodies[owner]` changed. Mirror into `App` fields only when `a.active == owner`, then `invalidate()`. Never call Session methods on the UI thread. The current YAML `OnConfirm` violates this.

### 4.2 Partial-failure conventions (follow exactly)
- `—` (em dash) for unknown or missing values, never `0`. See `podUsageCells`, `Row.ReadyText`/`desiredText` for `Desired<=0`, `kit.Chips` for an empty list, and `workloads.Detail` for empty facts.
- `Usage.Available=false` → no sample appended (`noteUsage`) and no number shown. A pod-metrics failure keeps node usage (`Usage` returns `usage, nil` with `Pods=nil`).
- Optional API NotFound → a notice string (`"CRD is not installed"`), not an error. Argo keeps **separate error fields per section** (`argoErr`, `argoRepoErr`, `argoClusterErr`), so one failing section does not blank the dashboard. New multi-source panels (pod detail metrics plus events plus data) follow this: each section owns its own error.
- `ApplyAll` and `CanIAll` report partial progress honestly (`applied int`), never "all ok".
- Errors pass through `publicError` (scrubs token, CA data, and kubeconfig mentions, and maps deadline to "timed out") before display.

### 4.3 RBAC inside orbstack
- The orbstack user is cluster-admin (`kubectl auth can-i '*' '*' -A` → yes), so Forbidden paths never occur naturally. They must be covered by:
  - unit tests with fake reactors returning `apierrors.NewForbidden`;
  - the impersonated-ServiceAccount live test (`TestLiveRBAC`), confined to the test namespace.
- Watches on forbidden kinds: `Session.Watch` starts informers for all ten kinds cluster-wide. On a restricted cluster, a Forbidden list makes the informer retry forever, and `KindSynced` stays false until `settleWatch`'s 12 s deadline. A12 `CanIAll` lets B skip known-denied kinds in UI states. Changing `Watch` itself to skip denied kinds is a P1 follow-up for stage A (`bindInformers`), listed here so nobody assumes cluster-admin.
- k3s on OrbStack is single-node: real drain or cordon would evict coredns, local-path-provisioner, and metrics-server and break the dev cluster. Only dry-run is allowed live.

### 4.4 Uncommitted diff the plan builds on
| File | Change | Used by |
|---|---|---|
| `cluster/metrics.go` | `PodUsage`, `Usage.Pods`, `podUsage` (namespace-wide list, failure leaves `Pods=nil`) | A11, W2, O3 |
| `cluster/helm.go` | `HelmValues` (`action.NewGetValues`) | A9, H4, H7 |
| `cluster/helm_test.go` | `TestHelmUpgradeDryRunDoesNotWrite` | A9 test seam |
| `cluster/catalog_test.go`, `desktop/app_test.go` | `KUBECONFIG` isolation (client-go pins the recommended path at init) | all tests |
| `desktop/browse.go` | `podTable(pods, usage)` with CPU/Memory, `podUsageMap`, `podUsageCells`, `milliText`, `byteText`, Pod detail calls `drawPodContainers`, `runAction("upgrade")` | B3, B4 |
| `desktop/containers.go` (new) | `podFor`, `drawPodContainers`, `drawContainerRow`, `containerStatus`, `containerState`, `containerDot` | B4 extends |
| `desktop/screens.go` | `detailTitle` (container in tab title), `openHelmUpgrade`, `runHelm` upgrade branch, helm state mirror | B0 move, B7 |
| `desktop/app.go`, `tabstate.go` | `helmUpgrade` field + save/load | B7 |
| `views/helm/view.go` | `Form.Upgrade`, `OnUpgrade` | B7 |
| `views/resource/view.go` (+test) | Release actions `upgrade, rollback, uninstall`, label "Upgrade" | B1 |
| `desktop/containers_test.go`, `metrics_test.go`, `helm_test.go` | row and panel tests | regression base |

Known defects in this diff:
- Upgrade fails with an empty chart. Fixed by A9.
- `placeholderColumns("pods")` lists 4 of the 6 columns. Fixed by B3.
- `byteText`/`milliText` duplicate `views/nodes` `byteText`/`milliText`. B3 should lift a single formatter into `internal/ui` (`kit`). Stage B owns `internal/ui`.

Commit this diff, or have the stage A and B owners explicitly carry it, before stage A starts.

### 4.5 Other risks
- **Write semantics**: `Apply` is SSA with `Force=true`, and `sanitizedYAML` strips `resourceVersion`, so edits are last-writer-wins and take field ownership from controllers. Example: applying a Deployment with `replicas` takes ownership from an HPA. B6 should show a warning when an object has an HPA target or several managers. Without `managedFields` in the YAML, this needs `GetObject` (A2) before stripping, or a new flag; decide during A2.
- **Masked Secret apply**: applying a masked Secret would write `"***"` (blocked by B6). The current reveal toggle re-fetches YAML, which discards unsaved edits.
- **Helm**:
  - Dry-run is client-only: no `lookup`, no server validation, and default kube version capabilities. A server-side dry-run (`DryRunOption: "server"`) would contact the cluster and is not used, deliberately, to keep dry-run harmless.
  - `HelmRollback` and `HelmUninstall` ignore `ctx`.
  - `HelmList` uses `s.Namespace()` only to initialize the storage driver.
- **Dependency growth**: A2 and A5 promote `k8s.io/kubectl` to direct. `go mod tidy` may need network. Keep imports to `pkg/describe`, `pkg/drain`, and `pkg/cmd/util` (DryRunStrategy only).
- **Developer kubeconfig contains real contexts** (EKS `god-system`, `ght-hz`, `ght-hz-nb`, `do-ght`, `default`). Any test or harness that uses `Session.Open()`, `Bootstrap`, or the default state file can reach them. The A0 `NewSessionAt` + explicit `Use("orbstack")` + `Current()` assertion is mandatory for live code. Unit tests must keep `KUBECONFIG` pointed at a temp path.
- **State-file clobbering**: `Session.Use` writes `UserConfigDir/nakube/context`, which the MCP process reads. Tests must use `NewSessionAt` or set `statePath`.
- **Pre-existing fixtures**: `default/demo-web` and metrics-server (installed about 15 minutes before this analysis) belong to the user, not to the `orbstack-harness` worker, which was read-only until it created its own `nakube-test-*` namespaces. Treat them as read-only and never assume they exist.
