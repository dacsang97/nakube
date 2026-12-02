package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	cmdutil "k8s.io/kubectl/pkg/cmd/util"
	"k8s.io/kubectl/pkg/drain"
)

const defaultDrainTimeout = 5 * time.Minute

// DrainOptions tunes Drain. GracePeriodSeconds <= 0 uses each pod's own
// terminationGracePeriodSeconds; a positive value overrides it. Timeout 0
// means five minutes. DryRun sends every write with DryRun=All.
type DrainOptions struct {
	Force              bool
	IgnoreDaemonSets   bool
	DeleteEmptyDirData bool
	DisableEviction    bool
	DryRun             bool
	GracePeriodSeconds int
	Timeout            time.Duration
}

// Cordon sets spec.unschedulable on node; false uncordons. A node already in
// the wanted state is not patched. It is not a dry run.
func (s *Session) Cordon(ctx context.Context, node string, unschedulable bool) error {
	return s.cordon(ctx, node, unschedulable, false)
}

// Drain cordons node, then evicts its pods (or deletes them with
// DisableEviction), honouring PodDisruptionBudgets, like `kubectl drain`.
// DaemonSet pods, mirror pods, unmanaged pods, and emptyDir pods are refused
// unless the matching option allows them; a refusal returns before any pod
// is evicted. DryRun: the cordon patch and every eviction are sent with
// DryRun=All, so nothing changes on the cluster. Partial failure: a node
// whose evictions fail stays cordoned and the error lists the failed pods.
func (s *Session) Drain(ctx context.Context, node string, opts DrainOptions) error {
	if err := s.cordon(ctx, node, true, opts.DryRun); err != nil {
		return err
	}
	cs, err := s.clientset()
	if err != nil {
		return err
	}
	return drain.RunNodeDrain(drainHelper(ctx, cs, opts), node)
}

func (s *Session) cordon(ctx context.Context, node string, unschedulable, dryRun bool) error {
	if node == "" {
		return errors.New("cordon requires a node name")
	}
	cs, err := s.clientset()
	if err != nil {
		return err
	}
	n, err := cs.CoreV1().Nodes().Get(ctx, node, metav1.GetOptions{})
	if err != nil {
		return err
	}
	h := drain.NewCordonHelper(n)
	if !h.UpdateIfRequired(unschedulable) {
		return nil
	}
	if err, patchErr := h.PatchOrReplaceWithContext(ctx, cs, dryRun); err != nil {
		if patchErr != nil {
			return fmt.Errorf("cordon %s: %w (patch: %v)", node, err, patchErr)
		}
		return fmt.Errorf("cordon %s: %w", node, err)
	}
	return nil
}

func drainHelper(ctx context.Context, cs kubernetes.Interface, opts DrainOptions) *drain.Helper {
	grace := -1
	if opts.GracePeriodSeconds > 0 {
		grace = opts.GracePeriodSeconds
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultDrainTimeout
	}
	h := &drain.Helper{
		Ctx:                 ctx,
		Client:              cs,
		Force:               opts.Force,
		GracePeriodSeconds:  grace,
		IgnoreAllDaemonSets: opts.IgnoreDaemonSets,
		DeleteEmptyDirData:  opts.DeleteEmptyDirData,
		DisableEviction:     opts.DisableEviction,
		Timeout:             timeout,
		Out:                 io.Discard,
		ErrOut:              io.Discard,
	}
	if opts.DryRun {
		h.DryRunStrategy = cmdutil.DryRunServer
	}
	return h
}
