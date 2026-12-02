# OrbStack cluster facts (context orbstack, read-only)

## Reachability

`kubectl --context orbstack version`
```
Client Version: v1.37.3
Kustomize Version: v5.8.1
Server Version: v1.36.5+orb1
```

`get nodes -o wide`
```
NAME       STATUS   ROLES           AGE   VERSION        INTERNAL-IP     EXTERNAL-IP   OS-IMAGE   KERNEL-VERSION                                CONTAINER-RUNTIME
orbstack   Ready    control-plane   41m   v1.36.5+orb1   192.168.139.2   <none>        OrbStack   7.2.12-orbstack-00394-gbecdd6130068 (arm64)   docker://29.8.2
```

## Namespaces

`get ns -o name`
```
namespace/default
namespace/kube-node-lease
namespace/kube-public
namespace/kube-system
```

## API availability

`api-resources --verbs=list -o name` grouped (64 total)

**workloads**: deployments.apps statefulsets.apps daemonsets.apps jobs.batch cronjobs.batch pods pods.metrics.k8s.io 

**config**: configmaps secrets events events.events.k8s.io serviceaccounts services ingressclasses.networking.k8s.io ingresses.networking.k8s.io networkpolicies.networking.k8s.io persistentvolumeclaims persistentvolumes 

**policy/rbac**: roles.rbac.authorization.k8s.io rolebindings.rbac.authorization.k8s.io clusterrolebindings.rbac.authorization.k8s.io clusterroles.rbac.authorization.k8s.io 

**autoscaling**: horizontalpodautoscalers.autoscaling poddisruptionbudgets.policy 

`get crd -o name`
```
customresourcedefinition.apiextensions.k8s.io/addons.k3s.cattle.io
customresourcedefinition.apiextensions.k8s.io/etcdsnapshotfiles.k3s.cattle.io
```

CRD count: 2

`get apiservices v1beta1.metrics.k8s.io -o yaml` status:
```
[{"lastTransitionTime":"2026-12-01T09:22:46Z","message":"all checks passed","reason":"Passed","status":"True","type":"Available"}]```

## RBAC

`auth can-i --list -n default`
```
Resources                                       Non-Resource URLs   Resource Names   Verbs
*.*                                             []                  []               [*]
                                                [*]                 []               [*]
selfsubjectreviews.authentication.k8s.io        []                  []               [create]
selfsubjectaccessreviews.authorization.k8s.io   []                  []               [create]
selfsubjectrulesreviews.authorization.k8s.io    []                  []               [create]
                                                [/api/*]            []               [get]
                                                [/api]              []               [get]
                                                [/apis/*]           []               [get]
                                                [/apis]             []               [get]
                                                [/healthz]          []               [get]
                                                [/healthz]          []               [get]
                                                [/livez]            []               [get]
                                                [/livez]            []               [get]
                                                [/openapi/*]        []               [get]
                                                [/openapi]          []               [get]
                                                [/readyz]           []               [get]
                                                [/readyz]           []               [get]
                                                [/version/]         []               [get]
                                                [/version/]         []               [get]
                                                [/version]          []               [get]
                                                [/version]          []               [get]
```

`auth can-i create namespace` → yes

`auth can-i delete deployment -n default` → yes

`auth can-i create pod -n default` → yes

## Helm

`helm --kube-context orbstack list -A`
```
NAME	NAMESPACE	REVISION	UPDATED	STATUS	CHART	APP VERSION
```

## Workloads snapshot

`get deploy,sts,ds,cronjob -A`
```
NAMESPACE     NAME                                     READY   UP-TO-DATE   AVAILABLE   AGE
default       deployment.apps/demo-web                 2/2     2            2           10m
kube-system   deployment.apps/coredns                  1/1     1            1           41m
kube-system   deployment.apps/local-path-provisioner   1/1     1            1           41m
kube-system   deployment.apps/metrics-server           1/1     1            1           15m
```

## nakube-* leftovers

Namespaces: none
Cluster-wide resources named nakube-*: none
