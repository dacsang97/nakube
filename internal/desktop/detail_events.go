package desktop

import (
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// maxObjectEvents bounds the Events section of one detail panel.
const maxObjectEvents = 20

// eventsFor returns the events about one object, newest first, at most
// maxObjectEvents. An event matches on its involved object's kind,
// namespace and name, or on its UID when uid is not empty (a recreated
// object keeps its name but not its UID, so the UID wins when it is known).
func eventsFor(items map[string]*corev1.Event, kind, namespace, name string, uid types.UID) []*corev1.Event {
	var out []*corev1.Event
	for _, ev := range items {
		if ev == nil {
			continue
		}
		ref := ev.InvolvedObject
		byUID := uid != "" && ref.UID == uid
		byName := ref.Kind == kind && ref.Namespace == namespace && ref.Name == name
		if uid != "" && ref.UID != "" && ref.UID != uid {
			byName = false // same name, different incarnation
		}
		if byUID || byName {
			out = append(out, ev)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := eventSeen(out[i]), eventSeen(out[j])
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > maxObjectEvents {
		out = out[:maxObjectEvents]
	}
	return out
}

// eventSeen is when an event last happened: the last timestamp, then the
// series, the event time, the first timestamp, and the creation time.
func eventSeen(ev *corev1.Event) time.Time {
	switch {
	case !ev.LastTimestamp.IsZero():
		return ev.LastTimestamp.Time
	case ev.Series != nil && !ev.Series.LastObservedTime.IsZero():
		return ev.Series.LastObservedTime.Time
	case !ev.EventTime.IsZero():
		return ev.EventTime.Time
	case !ev.FirstTimestamp.IsZero():
		return ev.FirstTimestamp.Time
	default:
		return ev.CreationTimestamp.Time
	}
}

// eventRows turns events into compact rows. The object is left out because
// the panel is already about it.
func eventRows(items []*corev1.Event, now time.Time) []kit.EventRow {
	rows := make([]kit.EventRow, len(items))
	for i, ev := range items {
		rows[i] = kit.EventRow{Time: kit.Age(eventSeen(ev), now), Type: ev.Type, Reason: ev.Reason, Message: ev.Message}
	}
	return rows
}

// drawEventsSection is the Events section every detail panel ends with. It
// reads the watch only, so it has no error of its own and never blocks the
// sections above it. No events draw nothing.
func (a *App) drawEventsSection(c *ui.Context, t *ui.Theme, kind, namespace, name string, uid types.UID) {
	a.mu.Lock()
	items := eventsFor(a.events, kind, namespace, name, uid)
	a.mu.Unlock()
	kit.EventList(c, t, eventRows(items, time.Now()), a.panelDensity(c))
}

// kindScreen is the screen that lists kind, or "" when none does.
func kindScreen(kind string) string {
	if kind == "Pod" {
		return "pods"
	}
	for _, id := range controllerIDs {
		if workloadKind(id).Kind == kind {
			return id
		}
	}
	for _, k := range GenericKinds() {
		if k.Kind == kind {
			return k.ID
		}
	}
	return ""
}
