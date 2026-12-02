# Live test convention (OrbStack only)

## Contract
- `scripts/orbstack-test.sh live` creates a throwaway namespace `nakube-test-<epoch>`, applies the fixtures, runs
  `go test -count=1 ./... -run 'Live' -v`, then deletes the namespace (also on SIGINT/SIGTERM).
- Env vars set by the harness: `NAKUBE_LIVE=1`, `NAKUBE_TEST_CONTEXT=orbstack`, `NAKUBE_TEST_NAMESPACE=<ns>`.
- Test names MUST start with `TestLive`.
- Each test MUST `t.Skip` unless `os.Getenv("NAKUBE_LIVE") == "1"` AND `os.Getenv("NAKUBE_TEST_CONTEXT") == "orbstack"`.
  Never read any other context name; never rely on kubeconfig current-context.
- Create/modify/delete objects ONLY in `NAKUBE_TEST_NAMESPACE`. Never touch `default`, `kube-system`, `demo-web`
  or anything pre-existing. Read-only access elsewhere (e.g. listing namespaces, nodes, metrics) is fine.
- Tests run in parallel packages: use `-count=1`, unique object names, and clean up what you create.

```go
func liveNS(t *testing.T) string {
    t.Helper()
    if os.Getenv("NAKUBE_LIVE") != "1" || os.Getenv("NAKUBE_TEST_CONTEXT") != "orbstack" {
        t.Skip("live tests need NAKUBE_LIVE=1 and NAKUBE_TEST_CONTEXT=orbstack")
    }
    ns := os.Getenv("NAKUBE_TEST_NAMESPACE")
    if ns == "" { t.Fatal("NAKUBE_TEST_NAMESPACE not set") }
    return ns
}
```

## Fixtures (`plans/reports/orchestrate-20261201-0936/fixtures/`, applied into the test namespace)
| file | objects |
|---|---|
| 01-deployment.yaml | Deployment `nk-demo` (2 replicas, nginx:1.27-alpine, app=nk-demo, port 80, req cpu 10m/mem 16Mi); harness waits for rollout |
| 02-config.yaml | ConfigMap `nk-config` (GREETING=hello, MODE=test); Secret `nk-secret` (TOKEN=nakube-test-not-a-real-secret) |
| 03-service.yaml | ClusterIP Service `nk-demo` (selector app=nk-demo, port 80) |
| 04-job.yaml | Job `nk-job` (busybox:1.36, `echo nakube-job-ok`, restartPolicy Never, backoffLimit 0); NOT waited on by harness, poll for completion in tests |

Cluster has metrics-server (metrics may lag ~1 min after pods start) and no ingress controller/CRDs beyond k3s ones.

## Constructing a `*cluster.Session` for `orbstack` today
Source: `internal/cluster/session.go`.
- `func NewSession() *Session` — no args; no context opened.
- `func (s *Session) Use(ctx context.Context, name string) error` — opens the named kubeconfig context via
  `ConfigOverrides{CurrentContext: name}` (kubeconfig file's current-context is NOT changed). Builds clientset, dynamic client, mapper.
  So: `s := cluster.NewSession(); err := s.Use(ctx, "orbstack")` pins the context.
- `Open(ctx)` instead reads the state file, falling back to kubeconfig current-context — do NOT use in live tests (not pinned).
- Namespace: Session stores only the kubeconfig default namespace of the context (`s.Namespace()`, empty for orbstack).
  There is no session-level namespace pin; pass `NAKUBE_TEST_NAMESPACE` explicitly to each cluster API call.
- Accessors: `Current()`, `Namespace()`, `Clientset()`, `RESTConfig()` (never log: may hold token), `ContextInfos()`, `Contexts()`.

### Side-effect hazard: `Use` writes the user's real state file
`Use` -> `openContext` -> `writeState(name)` writes `os.UserConfigDir()/nakube/context` (macOS:
`~/Library/Application Support/nakube/context`) — the file the MCP process and `Open` read. A live test calling
`Use("orbstack")` would silently change which context the real nakube app opens next. The override field `statePath`
is unexported, so only tests inside `package cluster` can set `s.statePath = filepath.Join(t.TempDir(), "context")`
(as `session_test.go` does). Tests in `internal/desktop` / `internal/views` cannot.

**Proposed minimal addition (not implemented):** an exported way to redirect/suppress the state file, e.g.
`func (s *Session) SetStatePath(p string) { s.mu.Lock(); s.statePath = p; s.mu.Unlock() }` (or a constructor
`NewSessionWithStatePath(p string) *Session`). Live tests then do
`s := cluster.NewSession(); s.SetStatePath(filepath.Join(t.TempDir(), "context")); s.Use(ctx, "orbstack")`.
Until it exists, live tests outside `package cluster` must not call `Use` without a workaround: export the real
`KUBECONFIG` path, then `t.Setenv("HOME", t.TempDir())` so `UserConfigDir` points at a temp dir (macOS uses
`$HOME/Library/Application Support`).

Note: the pattern `-run Live` also matches the pre-existing `TestClusterScreensStayLive` (internal/desktop); it is a
non-cluster test and passes harmlessly.

## Update: stage C conventions (plans/lens-parity.md §3.5, §4.3)
- Live test files carry the build tag `//go:build live`. Invocation:
  `go test -tags live -race -count=1 ./internal/cluster ./internal/desktop -run Live -v`.
- Desktop live tests build the pinned session with `cluster.NewSessionAt(tmp)` + `Use(ctx, "orbstack")` (arrives with stage A item A0)
  and NEVER call `Bootstrap` or `Session.Open` (they can select another context).
- Drain is dry-run only: the cluster is single-node k3s; a real cordon/drain would evict coredns, local-path-provisioner and metrics-server.
- The only cluster-scoped write allowed is a CRD under `*.nakube-test.dev`, created and deleted by the test itself.
- The RBAC test impersonates a ServiceAccount created in the test namespace.
- Harness checks after the run: `default/demo-web` generation+resourceVersion unchanged; no namespace labelled
  `nakube.dev/test=true` and no `nakube-test` CRD left (label every test namespace with `nakube.dev/test=true`).
