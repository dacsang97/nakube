package cluster

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	logScannerMaxLine = 1024 * 1024
	logFlushInterval  = 60 * time.Millisecond
	logFlushMaxLines  = 256
)

// DefaultContainerAnnotation names the container kubectl logs and exec use
// when a request names none.
const DefaultContainerAnnotation = "kubectl.kubernetes.io/default-container"

// DefaultContainer is the container a logs view or shell opens on when none
// is chosen, as kubectl and Lens pick it: the one DefaultContainerAnnotation
// names when the pod has it, else the first. "" when the pod has none.
func DefaultContainer(pod *corev1.Pod) string {
	if name := pod.Annotations[DefaultContainerAnnotation]; name != "" {
		for _, c := range pod.Spec.Containers {
			if c.Name == name {
				return name
			}
		}
	}
	if len(pod.Spec.Containers) == 0 {
		return ""
	}
	return pod.Spec.Containers[0].Name
}

// PodDefaultContainer reads the pod and returns its DefaultContainer, for a
// pod the caller has not seen yet. Logs and shells use it. It does not write.
func (s *Session) PodDefaultContainer(ctx context.Context, namespace, pod string) (string, error) {
	cs, err := s.clientset()
	if err != nil {
		return "", err
	}
	p, err := cs.CoreV1().Pods(namespace).Get(ctx, pod, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	return DefaultContainer(p), nil
}

// LogLine is one owned line from a fan-out stream.
type LogLine struct {
	Pod       string
	Container string
	Text      string
}

// StreamLogs follows one container. Each batch passed to onBatch is a copy.
func (s *Session) StreamLogs(ctx context.Context, namespace, pod, container string, follow bool, tail int64, onBatch func([]string)) error {
	return s.StreamLogsWith(ctx, namespace, pod, LogOptions{Container: container, Follow: follow, TailLines: tail}, onBatch)
}

// LogOptions selects a log stream. Zero TailLines and SinceSeconds mean
// "not set". Previous reads the last terminated instance of the container.
type LogOptions struct {
	Container    string
	Follow       bool
	Previous     bool
	Timestamps   bool
	TailLines    int64
	SinceSeconds int64
}

// StreamLogsWith streams one container's log with explicit options. Each
// batch passed to onBatch is a copy the callee owns; onBatch(nil) marks a
// stream that opened. A Previous request for a container that never
// restarted returns the server's error. It does not write.
func (s *Session) StreamLogsWith(ctx context.Context, namespace, pod string, opts LogOptions, onBatch func([]string)) error {
	cs, err := s.clientset()
	if err != nil {
		return err
	}
	stream, err := cs.CoreV1().Pods(namespace).GetLogs(pod, podLogOptions(opts)).Stream(ctx)
	if err != nil {
		return err
	}
	defer stream.Close()
	if onBatch != nil {
		onBatch(nil)
	}
	return scanLogStream(ctx, stream, onBatch)
}

func podLogOptions(opts LogOptions) *corev1.PodLogOptions {
	out := &corev1.PodLogOptions{
		Container:  opts.Container,
		Follow:     opts.Follow,
		Previous:   opts.Previous,
		Timestamps: opts.Timestamps,
	}
	if opts.TailLines > 0 {
		tail := opts.TailLines
		out.TailLines = &tail
	}
	if opts.SinceSeconds > 0 {
		since := opts.SinceSeconds
		out.SinceSeconds = &since
	}
	return out
}

// FanoutLogs lists pods by selector and starts one stream per container,
// each with opts (Follow, Previous, Timestamps, TailLines, SinceSeconds;
// opts.Container is ignored: every container streams, and the lines carry
// theirs). Lines are tagged with pod and container. Each batch is copied
// before return. It returns once every stream ends, with the streams'
// errors joined; a selector matching no pod is an error too, so an empty
// view says why. It does not write.
func (s *Session) FanoutLogs(ctx context.Context, namespace, selector string, opts LogOptions, onBatch func([]LogLine)) error {
	cs, err := s.clientset()
	if err != nil {
		return err
	}
	list, err := cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return err
	}
	targets := fanoutTargets(list.Items)
	if len(targets) == 0 {
		return fmt.Errorf("no pods match %s in %s", selector, namespace)
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, target := range targets {
		wg.Add(1)
		go func(podName, container string) {
			defer wg.Done()
			one := opts
			one.Container = container
			err := s.StreamLogsWith(ctx, namespace, podName, one, func(lines []string) {
				if onBatch == nil {
					return
				}
				onBatch(tagLines(podName, container, lines))
			})
			if err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s/%s: %w", podName, container, err))
				mu.Unlock()
			}
		}(target.pod, target.container)
	}
	wg.Wait()
	return errors.Join(errs...)
}

type logTarget struct {
	pod       string
	container string
}

func fanoutTargets(pods []corev1.Pod) []logTarget {
	var out []logTarget
	for i := range pods {
		pod := &pods[i]
		for _, container := range pod.Spec.Containers {
			out = append(out, logTarget{pod: pod.Name, container: container.Name})
		}
	}
	return out
}

func tagLines(pod, container string, lines []string) []LogLine {
	owned := ownLines(lines)
	out := make([]LogLine, len(owned))
	for i, text := range owned {
		out[i] = LogLine{Pod: pod, Container: container, Text: text}
	}
	return out
}

func ownLines(lines []string) []string {
	if lines == nil {
		return nil
	}
	out := make([]string, len(lines))
	copy(out, lines)
	return out
}

func deliverLines(lines []string, onBatch func([]string)) {
	if onBatch == nil || len(lines) == 0 {
		return
	}
	onBatch(ownLines(lines))
}

func scanLogStream(ctx context.Context, r io.Reader, onBatch func([]string)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), logScannerMaxLine)
	batch := make([]string, 0, 64)
	flush := func() {
		deliverLines(batch, onBatch)
		batch = batch[:0]
	}

	lines := make(chan string, logFlushMaxLines)
	errCh := make(chan error, 1)
	go func() {
		defer close(lines)
		for sc.Scan() {
			select {
			case <-ctx.Done():
				return
			case lines <- sc.Text():
			}
		}
		if err := sc.Err(); err != nil && ctx.Err() == nil {
			errCh <- err
		}
	}()

	ticker := time.NewTicker(logFlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-lines:
			if !ok {
				if ctx.Err() == nil {
					flush()
				}
				select {
				case err := <-errCh:
					return err
				default:
					return nil
				}
			}
			batch = append(batch, line)
			if len(batch) >= logFlushMaxLines {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}
