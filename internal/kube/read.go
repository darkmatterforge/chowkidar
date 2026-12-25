package kube

import (
	"fmt"
	"strconv"
	"time"

	"chowkidar/internal/rules"
)

const (
	leastGrace = 2 * time.Minute // for a new copy to become ready
	// A container with no health check is ready the moment it starts, so one that keeps
	// crashing looks fine for a few seconds each time.
	provesItself = time.Minute
	leavesBy     = time.Minute // after it should be gone; later than that its node is lost
	loopAfter    = 2           // restarts, before it's a loop and not one bad moment
)

func itoa(n int) string { return strconv.Itoa(n) }

// trouble is why a copy doesn't run, and whether Kubernetes is busy restarting it.
type trouble struct {
	why  string
	loop bool
}

// reading judges a workload by how many of its copies are ready, and says why the
// others aren't.
func reading(w *workload, pods []*pod, now time.Time) rules.Reading {
	want, ready := w.want(), w.ready()
	if want == 0 {
		if w.kind == daemonSet {
			return rules.Reading{Result: rules.Good, Why: "no node asks for a copy"}
		}
		return rules.Reading{Result: rules.StoppedClean, Why: "scaled down to no copies"}
	}
	var wrong *trouble
	moving, grace := 0, leastGrace // copies that are starting, or making room for a new one
	for _, c := range w.Spec.Template.Spec.Containers {
		grace = max(grace, c.Startup.window()+c.Readiness.window())
	}
	for _, p := range pods {
		if gone := p.Metadata.Deleted; gone != nil && now.Before(gone.Add(leavesBy)) {
			moving++
		}
		if !p.counts() {
			continue
		}
		if t := p.trouble(now); t != nil && (wrong == nil || wrong.loop && !t.loop) {
			wrong = t
		} else if t == nil && !p.ready() && now.Sub(p.began()) < grace {
			moving++
		}
	}
	count := fmt.Sprintf("%d of %d copies ready", ready, want)
	switch {
	case w.Status.Observed < w.Metadata.Generation: // these numbers are from before a change
		return rules.Reading{Result: rules.Starting, Why: "taking in a change", Grace: grace}
	case ready >= want && stalled(w):
		return rules.Reading{Result: rules.Bad, Why: "its new version doesn't start" + because(wrong)}
	case ready >= want && (wrong == nil || !wrong.loop || !w.rolledOut()):
		return rules.Reading{Result: rules.Good, Why: count}
	case wrong != nil && wrong.loop:
		return rules.Reading{Result: rules.Restarting, Why: count + because(wrong)}
	case wrong != nil:
		return rules.Reading{Result: rules.Bad, Why: count + because(wrong)}
	case ready+moving >= want:
		return rules.Reading{Result: rules.Starting, Why: count, Grace: grace}
	}
	for _, c := range w.Status.Conditions {
		if c.Type == "ReplicaFailure" && c.Status == "True" {
			return rules.Reading{Result: rules.Bad, Why: count + ": " + c.Message}
		}
	}
	return rules.Reading{Result: rules.Bad, Why: count}
}

func because(t *trouble) string {
	if t == nil {
		return ""
	}
	return ": " + t.why
}

// stalled says whether Kubernetes gave up on rolling out a new version. The old one
// still runs then, so the number of copies looks fine.
func stalled(w *workload) bool {
	for _, c := range w.Status.Conditions {
		if c.Type == "Progressing" && c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
			return true
		}
	}
	return false
}

// began is when a copy, or its container after a restart, last started.
func (p *pod) began() time.Time {
	at := p.Metadata.Created
	for _, s := range p.Status.Containers {
		if s.State.Running != nil && s.State.Running.Since.After(at) {
			at = s.State.Running.Since
		}
	}
	return at
}

// waits are the reasons a container can have for not running that don't go away by
// themselves. Anything else, such as ContainerCreating, is a normal part of starting.
var waits = map[string]string{
	"ImagePullBackOff":           "its image can't be downloaded",
	"ErrImagePull":               "its image can't be downloaded",
	"InvalidImageName":           "the name of its image isn't right",
	"ErrImageNeverPull":          "its image isn't on the node",
	"CreateContainerConfigError": "a ConfigMap or Secret it needs is missing",
	"CreateContainerError":       "its container can't be made",
	"RunContainerError":          "its container can't be started",
}

func (p *pod) trouble(now time.Time) *trouble {
	for _, c := range p.Status.Conditions {
		if c.Type == "PodScheduled" && c.Status == "False" && c.Reason == "Unschedulable" {
			return &trouble{why: "no node can take it, " + c.Message}
		}
	}
	for i, s := range append(p.Status.First[:len(p.Status.First):len(p.Status.First)], p.Status.Containers...) {
		w, last, end := s.State.Waiting, s.Last.Ended, s.State.Ended
		first := i < len(p.Status.First) // one that must end before the others start
		switch {
		case end != nil && (end.Code != 0 || !first): // the moment between a crash and the next start
			return &trouble{why: "it " + end.why() + ", " + times(s.Restarts+1), loop: true}
		case w != nil && w.Reason == "CrashLoopBackOff":
			if last == nil {
				return &trouble{why: "it keeps crashing", loop: true}
			}
			return &trouble{why: "it " + last.why() + ", " + times(s.Restarts), loop: true}
		case w != nil && waits[w.Reason] != "":
			return &trouble{why: waits[w.Reason]}
		case s.State.Running != nil && last != nil && last.Code != 0 && s.Restarts >= loopAfter && now.Sub(s.State.Running.Since) < provesItself:
			return &trouble{why: "it " + last.why() + ", " + times(s.Restarts), loop: true}
		}
	}
	return nil
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return itoa(n) + " times"
}
