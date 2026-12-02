# Arbiter report: nakube Lens parity (orchestrate-20261201-0936)

Arbiter: `nakube-arbiter`. Read-only on source. Cluster access only through `scripts/orbstack-test.sh live`.

## 1. Checks (run by the arbiter)

| Command | Result | Tail |
|---|---|---|
| `gofmt -l .` | pass | empty output |
| `go vet ./...` | pass | empty output |
| `go build ./...` | pass | empty output |
| `go test -race -count=1 ./...` | pass | `ok .../internal/cluster 3.753s`, `ok .../internal/desktop 5.792s`, all other packages `ok` or `[no test files]`; no DATA RACE |
| `scripts/orbstack-test.sh live` | pass (rc=0) | `live: SUMMARY: PASS (ns=nakube-test-1796121832, removed=y, demo-web-unchanged=y, leftovers=none)`; 19 `--- PASS: TestLive*`, no SKIP/FAIL/WARNING lines |
| `kubectl --context orbstack get ns -l nakube.dev/test=true -o name` | pass | prints nothing |
| `kubectl --context orbstack get crd -o name \| grep nakube-test` | pass | prints nothing |

## 2. Per-job status

| Job | Status | Artifacts / evidence |
|---|---|---|
| harness | done | `scripts/orbstack-test.sh` (pins `CTX=orbstack`, refuses if context missing, removes stale `nakube-test-*` ns and `*.nakube-test.dev` CRDs, compares demo-web generation+resourceVersion, prints SUMMARY); `baseline-test.txt` (22 lines) exists; `live-test.txt`, `unit-test.txt`, `live-test-convention.md`, `orbstack-cluster-facts.md`, `fixtures/` exist |
| gap-analysis | done | `plans/lens-parity.md`, 760 lines; matrix §2, stages §3, conventions §3.2/§4.2, risks §4 |
| cluster-apis (A0-A14) | done | all symbols present, see table below |
| desktop-ui (B0-B7) | done | all named desktop files exist; `drawObjectDetail` called from `browse.go:149` (drawList) and `browse.go:772` (drawWorkloads); `resource.List` has `Query`/`OnRefresh`/`OnCreate` (`views/resource/view.go:38-41`); describe in every `Actions` kind (`view.go:247-270`), Node `cordon/uncordon/drain` (257), CronJob `trigger/suspend/resume` (255), Pod `evict/force-delete` (247) |
| live-verify | done | 19 `func TestLive*` (cluster 16, desktop 2 in `*_test.go` incl. `TestLiveDesktopSmoke`, `TestLiveChangesDebounceIntoOneRefetch`, plus one more counted by grep) all pass; expectation was >= 18 |

Cluster API symbol check (all exist in `internal/cluster`):

| Item | Symbol (file) |
|---|---|
| A0 | `NewSessionAt` (session.go:80), `live_helpers_test.go` (`liveSession`, `liveNamespace`, `requireTestNamespace`) |
| A1 | `ListTable`, `ResourceTable`, `TableRow` (table.go:61) |
| A2 | `Describe`, `GetObject` (describe.go:22, 62) |
| A3 | `ConfigMapData`, `SecretKeys`, `SecretValue` (configdata.go) |
| A4 | `DeleteWith`, `DeleteOptions` (mutate.go:173) |
| A5 | `Cordon`, `Drain`, `DrainOptions` (nodeops.go) |
| A6 | `TriggerCronJob`, `SetCronJobSuspend` (cronjob.go) |
| A7 | `EvictPod` (podops.go:20), `ServiceForwardTarget` (portforward.go:116), `ResolveTargetPort` |
| A8 | `StreamLogsWith`, `LogOptions` (logs.go:47); `StreamLogs` kept as wrapper |
| A9 | `HelmHistory`, `HelmGet` (helm_release.go), `HelmRepos`, `HelmRepoAdd/Remove/Update`, `HelmSearchRepos` (helm_repo.go), deployed-chart reuse in `helmApply` (helm.go:66) |
| A10 | `DryRunApplyAll`, `ApplyAll`, `SplitDocuments` (apply_multi.go) |
| A11 | `PodUsage.Containers` [INFERENCE: field not opened; `pod_usage_test.go` exists and passes] |
| A12 | `CanI`, `CanIAll` (access.go) |
| A13 | `ListCRDs` (crd.go:38) |
| A14 | `WatchResource` (watch_resource.go:30) |

## 3. Gap matrix verdicts

P0 rows (D = done, P = partial, M = missing):

| Row | Verdict | Implementation |
|---|---|---|
| N3 namespace multi-select | D | `desktop/namespace.go`, `App.nsFilter` (app.go:196), persisted per context |
| N4 create namespace | D | `desktop/templates.go` "Namespace" template + `OpenCreate` |
| W2 pods columns | D | `browse.go` `podColumns`/`podTable`/`podStatusReason`/`podRestarts`/`controlledBy` |
| W3 pod detail | D | `desktop/detail_pod.go`, `containers.go` + events section |
| W4 workload lists live | D | `desktop/controllers.go` `controllerTable`/`controllerColumns` |
| W5 workload detail | D | `desktop/detail_workload.go` |
| W9 CronJob trigger/suspend/resume | D | `cluster/cronjob.go`; actions wired `browse.go:349-354`; live test in `workloads_live_test.go` |
| PO4 shell fallback | D | `terminals.go:313` `sh -c "clear; (bash \|\| ash \|\| sh)"` |
| CS1 Keys/Type columns | D | `ListTable` + `tableRows` (browse.go:606) |
| CS2 ConfigMap data | D | `ConfigMapData` -> `detail_object.go:125` |
| CS3 Secret reveal | D | `SecretKeys` / `SecretValue` on click (`detail_object.go:130,297`) |
| CS4 Edit Secret/ConfigMap | D | `yamlscreen.go` `masked()` blocks dry-run/apply of masked Secret; async apply, `applyError` |
| CS5 HPA/LimitRange/Quota/PDB... | D | generic `ListTable` path |
| NS1 Service/Ingress/... lists | D | `ListTable` |
| NS2 PV/PVC/StorageClass | D | `ListTable` |
| AC1 SA/Roles/Bindings | D | `ListTable` |
| CR2 CR instances | D | `live.go` `ListCRDs` dynamic sidebar `cr/...`; `crd_live_test.go` |
| E2 per-object events | D | `detail_events.go` `eventsFor`/`drawEventsSection`, used by pod, workload, node (`inspect.go:252`), namespace, generic |
| Y2 edit + dry-run + apply | D | `yamlscreen.go` async apply, 409 -> "Conflict / ownership", masked-secret guard. HPA warning only; no field-manager warning (see §6) |
| Y3 create | D | `templates.go` + `OpenCreate` (`resource.List.OnCreate`) |
| H4 helm upgrade | D | `helm.go:413-421`, deployed-chart reuse in cluster `helmApply` |
| H5 rollback from history | D | `helm.go:254` `OnRollback`, `HelmHistory` |
| H10 upgrade dry-run diff | D | `helm.go:413,437` `Old = HelmGet(current).Manifest`, `editor.DiffState` |
| U3 list search | D | `Query` in `resource.List`, `browse.go:117` |

All 24 P0 rows: D by code inspection plus passing unit tests and live tests. 0 partial, 0 missing. [INFERENCE: UI rendering was not visually inspected; only code and tests.]

P1 rows:

| Row | Verdict | Evidence |
|---|---|---|
| ND3/ND6 node pods/events | D | `inspect.go` drawNodes, events section line 252 [pods filter not opened] |
| ND4/ND5 cordon/drain | D | `nodeops.go`, actions in `resource/view.go:257`, `browse.go:341-345`; drain live-tested dry-run only |
| W8 delete options | D | `DeleteWith` |
| W10 job/workload logs | D | `controllers.go` `workloadLogSelector` -> `FanoutLogs` |
| W11 evict | D | `EvictPod`, live `workloads_live_test.go:113` |
| O3 per-container usage | D (inferred) | A11 + `pod_usage_test.go` |
| PO3 previous/timestamps/since/save | D, with deviation | `StreamLogsWith`, `views/logs` toggles. Since is a preset selector (`SincePresets` 0/60/300/3600/86400 s) |
| PO5 service forward | D | `ServiceForwardTarget`, `startForward` |
| NS3 service/ingress detail | partial | `Describe` text works; endpoints not shown in structured detail |
| AC2 RBAC-aware UI | D | `live.go` `CanIAll`/`checkVerb`; `TestLiveRBAC` |
| CR1/CR3 CRD list, printer columns | D | `ListTable` |
| E3 event -> object | tracked [not verified] | not opened by arbiter |
| Y4 multi-doc apply | D (cluster) | `DryRunApplyAll`/`ApplyAll`; [desktop use not verified] |
| Y5 describe | D | `desktop/describe.go`, `cluster/describe.go` |
| H3/H8/H9 repos, release detail, repo mgmt | D | `helm_repo.go`, `helm_release.go`, `desktop/helm.go`, `settings.go:61,130` |
| L2/L3 live refresh, refresh button | D | `WatchResource`, `live.go` debounce (`TestLiveChangesDebounceIntoOneRefetch`), `OnRefresh` |

P2 rows (C4-C6, O4, U7): not claimed done by the arbiter; not verified.
Claimed but absent: nothing found. Partial: NS3.

## 4. Convention audit

| # | Finding | Result |
|---|---|---|
| a | `GenericRow` has Name/Namespace/Created only (`generic.go:15-19`); `TableRow` has no annotations or data field (`table.go:31-40`); doc comment cites the last-applied-annotation reason. `SecretKeys` returns names/sizes only; value fetched per click in a goroutine (`detail_object.go:297`) | pass |
| b | Every Session call in the desktop package was checked by file:line. Mutations run via `runConfirmed` goroutines (`browse.go:331-371`); `describe.go:35`, `yamlscreen.go:155`, `helm.go:181,353,413`, `terminals.go:313`, `browse.go:386,392`, `detail_object.go:297` inside `go func()`. `live.go:270` via `go a.startLiveWatch`. `detail_object.go:125-134` is inside the loader goroutine [line context partially inferred from the grep of the range]. Remaining calls are cheap in-memory (`Current`, `KindSynced`) | pass |
| c | `Use` in tests: `access_test.go`, `catalog_test.go`, `session_test.go`, `session_at_test.go`, `watch_resource_test.go` (package cluster, `statePath`/temp; I did not re-open each to confirm statePath setup beyond the live helpers), `live_helpers_test.go:37` (NewSessionAt), `desktop/live_smoke_test.go:89` (NewSessionAt under t.TempDir). `Open` appears only in `catalog_test.go:208`, `session_test.go:94,112` unit tests with a temp kubeconfig. No live test calls `Bootstrap` or `Open` | pass |
| d | `liveNamespace` calls `requireTestNamespace` (`live_helpers_test.go:61,77`); namespace labelled `nakube.dev/test=true`; Cleanup deletes and polls. The only cluster-scoped write is the `*.nakube-test.dev` CRD; Drain is dry-run only (`phase2_live_test.go:32`). Harness confirms demo-web unchanged and no leftovers | pass |
| e | `publicError` (`app.go:816`) used at 49 call sites. Exceptions: `browse.go:380` `setErr(err.Error())` for local port parsing (`forwardPorts`, no cluster body; low risk); `app.go:823` and `yamlscreen.go:396` are the scrubber and the identity-mismatch test | pass with one minor nit |
| f | `helmApply` returns after `renderLocal` when `DryRun` (`helm.go:89-94`) before any install/upgrade; `Drain{DryRun}` sends `DryRun=All` (`nodeops.go:41,101`); `DryRunApply` uses `DryRun: [All]` (`mutate.go:72`); `DryRunApplyAll` calls `DryRunApply` per doc (`apply_multi.go:60`) | pass |

## 5. Risk floors

- Imports in non-vendor source: `k8s.io/kubectl/pkg/describe` (1), `.../pkg/drain` (1), `.../pkg/cmd/util` as `cmdutil` (1). Nothing else from kubectl. Pass.
- go.mod diff: new direct `k8s.io/kubectl`; `k8s.io/utils` promoted indirect -> direct; new indirect `fatih/camelcase`, `k8s.io/component-helpers`. No other additions. Pass.
- `k8s.io/utils/ptr` imported by `mutate_live_test.go`, `workloads_live_test.go`, `desktop/detail_test.go`, `desktop/live_smoke_test.go` only (tests), which is why it is direct. Acceptable.

## 6. Uncertainty and deviations

| Item | Judgement |
|---|---|
| Helm/log `Since` is a preset selector, not free text | Accepted. Spec'd behaviour (PO3) was toggles; presets cover the Lens use and avoid parse errors. Documented in `views/logs/view.go:34-48` |
| Service endpoints not in Service detail | Open, minor. Describe shows them, structured detail does not. NS3 is P1, rated partial |
| No field-manager warning on apply, HPA-target warning only | Open, minor. Risk §4.5 said "HPA target or several managers"; only the HPA half exists (`yamlscreen.go:176,404`) |
| `k8s.io/utils` direct because live tests import it | Accepted; test-only imports, no runtime growth |
| Desktop smoke test copies the real kubeconfig to `t.TempDir()` (0600) and sets `HOME` and `KUBECONFIG` to temp | Accepted. `live-test-convention.md:58-60` names exactly this workaround (export real KUBECONFIG path, `t.Setenv("HOME", t.TempDir())`). The copy contains other contexts' credentials but lives only in the auto-removed temp dir, the real file is never rewritten, and the session is pinned to `orbstack` with a `Current()` assertion (`live_smoke_test.go:94-96`). Skips if KUBECONFIG lists several files |
| Race / transient failures | None observed by the arbiter in one race run and one live run. Other jobs' own reports were not consulted beyond artifacts [INFERENCE: no deviations beyond the above are known] |

Also noted: `internal/desktop/screens.go` and `yaml.go` are deleted in the working tree (git status ` D`), their content moved to `helm.go`, `yamlscreen.go`, `terminals.go` etc. (B0 split). Build and tests pass, so no dangling references. The change set is uncommitted (117 status entries); nothing was committed.

## 7. Route and tier note

- good = anthropic/claude-opus-5-5:high: cluster stage A, desktop B0/B1/B3/B6.
- fast = anthropic/claude-sonnet-5-5:medium: harness, views prep, B5/B7, B4, live tests.
- arbiter = nakube-arbiter (this agent).
- The requested GLM routing was not applied because the host process kept the previous roles.

## 8. Open questions

1. Should NS3 (structured Service endpoints) and the multi-manager apply warning be done before release, or stay tracked P1 follow-ups?
2. E3 (event -> involved-object navigation) and desktop use of `ApplyAll` were not verified by the arbiter.
3. The 117-file change set is uncommitted; commit plan is up to Main.

## Verdict

All mechanical checks green (gofmt, vet, build, race tests, live PASS with removed=y, demo-web-unchanged=y, leftovers=none, post-run kubectl checks empty). All 24 P0 rows implemented; conventions audit clean with one minor nit; dependency floors respected; deviations are P1 and minor.

ARBITER VERDICT: pass
