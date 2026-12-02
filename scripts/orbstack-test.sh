#!/usr/bin/env bash
# nakube test harness. Only ever touches the `orbstack` kube context.
# Default mode needs no cluster. `live` creates and deletes throwaway `nakube-test-*`
# namespaces (and a test CRD under *.nakube-test.dev) and checks nothing else changed.
# Leftover nakube-test-* namespaces and *.nakube-test.dev CRDs from killed runs are removed first.
# Usage: scripts/orbstack-test.sh [live]
set -uo pipefail
CTX=orbstack
export NAKUBE_TEST_CONTEXT=$CTX
cd "$(dirname "$0")/.."

if ! kubectl config get-contexts -o name 2>/dev/null | grep -qx "$CTX"; then
  echo "ERROR: kube context '$CTX' not found; refusing to run." >&2
  exit 2
fi

case "${1:-}" in
  "")
    echo "== go vet ./..."; go vet ./... || exit 1
    echo "== go test ./..."; go test ./... || exit 1
    ;;
  live)
    FIX=plans/reports/orchestrate-20261201-0936/fixtures
    OUT=plans/reports/orchestrate-20261201-0936/live-test.txt
    K=(kubectl --context "$CTX")
    NS=""; REMOVED=n; RC=1
    DEMO_BEFORE=""; DEMO_AFTER=""; DEMO=n/a; LEFT=none
    demo_state() { "${K[@]}" -n default get deploy demo-web -o jsonpath='{.metadata.generation} {.metadata.resourceVersion}' 2>/dev/null; }

    stale=$("${K[@]}" get ns -o name 2>/dev/null | sed 's|^namespace/||' | grep '^nakube-test-' || true)
    if [ -n "$stale" ]; then
      echo "live: removing leftover namespaces:"; echo "$stale" | sed 's/^/  /'
      # shellcheck disable=SC2086
      "${K[@]}" delete ns $stale --wait=true --timeout=90s || echo "live: WARNING: leftover cleanup incomplete" >&2
    fi

    stale_crds=$("${K[@]}" get crd -o name 2>/dev/null | sed 's|^[^/]*/||' | grep '\.nakube-test\.dev$' || true)
    if [ -n "$stale_crds" ]; then
      echo "live: removing leftover CRDs:"; echo "$stale_crds" | sed 's/^/  /'
      # shellcheck disable=SC2086
      "${K[@]}" delete crd $stale_crds --wait=true --timeout=90s || echo "live: WARNING: leftover CRD cleanup incomplete" >&2
    fi

    NS="nakube-test-$(date +%s)"
    teardown() {
      trap - EXIT INT TERM
      if [ -n "$DEMO_BEFORE" ]; then
        DEMO_AFTER=$(demo_state || true)
        if [ "$DEMO_BEFORE" = "$DEMO_AFTER" ]; then DEMO=y; else
          DEMO=n; RC=1
          echo "live: WARNING: default/demo-web changed (before=$DEMO_BEFORE after=$DEMO_AFTER)"
        fi
      fi
      if [ -n "$NS" ] && "${K[@]}" get ns "$NS" >/dev/null 2>&1; then
        if ! "${K[@]}" delete ns "$NS" --wait=true --timeout=90s; then
          echo "live: WARNING: wait-delete of $NS failed; retrying with --wait=false" >&2
          "${K[@]}" delete ns "$NS" --wait=false || true
        fi
      fi
      if "${K[@]}" get ns -o name 2>/dev/null | grep -q "nakube-test"; then REMOVED=n; else REMOVED=y; fi
      left=$({ "${K[@]}" get ns -l nakube.dev/test=true -o name 2>/dev/null; "${K[@]}" get crd -o name 2>/dev/null | grep nakube-test; } || true)
      if [ -n "$left" ]; then
        LEFT=$(echo "$left" | tr '\n' ',' | sed 's/,$//')
        echo "live: leftovers:"; echo "$left" | sed 's/^/  /'; RC=1
      else
        echo "live: leftovers: none"
      fi
      if [ "$REMOVED" = n ]; then RC=1; fi
      if [ "$RC" -eq 0 ]; then R=PASS; else R=FAIL; fi
      echo "live: SUMMARY: $R (ns=$NS, removed=$REMOVED, demo-web-unchanged=$DEMO, leftovers=$LEFT)"
      exit "$RC"
    }
    trap teardown EXIT
    trap 'RC=130; exit 130' INT
    trap 'RC=143; exit 143' TERM

    if "${K[@]}" -n default get deploy demo-web >/dev/null 2>&1; then DEMO_BEFORE=$(demo_state); fi
    "${K[@]}" create ns "$NS" || { RC=1; exit 1; }
    "${K[@]}" label ns "$NS" nakube.dev/test=true || true
    "${K[@]}" -n "$NS" apply -f "$FIX/" || { RC=1; exit 1; }
    "${K[@]}" -n "$NS" rollout status deploy/nk-demo --timeout=90s || { RC=1; exit 1; }

    export NAKUBE_LIVE=1 NAKUBE_TEST_CONTEXT=$CTX NAKUBE_TEST_NAMESPACE=$NS
    go test -tags live -race -count=1 ./internal/cluster ./internal/desktop -run Live -v 2>&1 | tee "$OUT"
    RC=${PIPESTATUS[0]}
    ;;
  *) echo "usage: $0 [live]" >&2; exit 2 ;;
esac
