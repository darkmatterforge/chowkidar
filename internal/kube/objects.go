package kube

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Only the parts of Kubernetes' objects that are used here.

type meta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	Generation  int64             `json:"generation"`
	Created     time.Time         `json:"creationTimestamp"`
	Deleted     *time.Time        `json:"deletionTimestamp"`
}

type condition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type probe struct {
	Delay    int `json:"initialDelaySeconds"`
	Period   int `json:"periodSeconds"`
	Failures int `json:"failureThreshold"`
}

// window is the longest a probe allows before it says no.
func (p *probe) window() time.Duration {
	if p == nil {
		return 0
	}
	return time.Duration(p.Delay+cmp.Or(p.Period, 10)*cmp.Or(p.Failures, 3)) * time.Second
}

type container struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	Pull  string `json:"imagePullPolicy"`
	Env   []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"env"`
	Resources struct {
		Limits map[string]string `json:"limits"`
	} `json:"resources"`
	Startup   *probe `json:"startupProbe"`
	Readiness *probe `json:"readinessProbe"`
}

type podSpec struct {
	Node       string      `json:"nodeName"`
	Containers []container `json:"containers"`
}

// workload is a Deployment, StatefulSet or DaemonSet: what people think of as one app.
type workload struct {
	kind     kind
	Metadata meta `json:"metadata"`
	Spec     struct {
		Replicas *int     `json:"replicas"`
		Selector selector `json:"selector"`
		Update   struct {
			Type string `json:"type"`
		} `json:"updateStrategy"`
		Template struct {
			Metadata meta    `json:"metadata"`
			Spec     podSpec `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		Observed   int64       `json:"observedGeneration"`
		Replicas   int         `json:"replicas"`
		Ready      int         `json:"readyReplicas"`
		Updated    int         `json:"updatedReplicas"`
		Conditions []condition `json:"conditions"`
		Revision   string      `json:"updateRevision"` // a StatefulSet's newest
		// a DaemonSet has its own names for the same
		Wanted      int `json:"desiredNumberScheduled"`
		NodeReady   int `json:"numberReady"`
		NodeUpdated int `json:"updatedNumberScheduled"`
	} `json:"status"`
}

type kind string

const (
	deployment  kind = "deployment"
	statefulSet kind = "statefulset"
	daemonSet   kind = "daemonset"
)

// kinds in the order in which they get a name first.
var kinds = []kind{deployment, statefulSet, daemonSet}

// id tells workloads apart that share a name, and is what a script gets.
func (w *workload) id() string {
	return w.Metadata.Namespace + "/" + string(w.kind) + "/" + w.Metadata.Name
}

func (w *workload) path() string {
	return "/apis/apps/v1/namespaces/" + w.Metadata.Namespace + "/" + string(w.kind) + "s/" + w.Metadata.Name
}

func (w *workload) want() int {
	switch {
	case w.kind == daemonSet:
		return w.Status.Wanted
	case w.Spec.Replicas == nil:
		return 1
	}
	return *w.Spec.Replicas
}

func (w *workload) ready() int { return w.Status.Ready + w.Status.NodeReady }

// rolledOut says whether every copy runs the newest version, and no older one is left.
func (w *workload) rolledOut() bool {
	n := w.want()
	return w.Status.Observed >= w.Metadata.Generation && w.Status.Updated+w.Status.NodeUpdated >= n && w.ready() >= n &&
		(w.kind == daemonSet || w.Status.Replicas == n)
}

// main is the container the workload is about: the one it names itself, the one that is
// called like it, or else the first.
func (w *workload) main() *container {
	list := w.Spec.Template.Spec.Containers
	for _, name := range []string{w.Spec.Template.Metadata.Annotations["kubectl.kubernetes.io/default-container"], w.Metadata.Name} {
		if i := slices.IndexFunc(list, func(c container) bool { return c.Name == name }); i >= 0 {
			return &list[i]
		}
	}
	if len(list) == 0 {
		return &container{}
	}
	return &list[0]
}

// plumbing says whether the cluster made this by itself: k3s runs a small DaemonSet for
// every load balancer, which would bury the apps people know.
func (w *workload) plumbing() bool {
	return w.Metadata.Labels["svccontroller.k3s.cattle.io/svcname"] != ""
}

// keeper names the tool that sets the workload's version from somewhere else, and so
// would undo a change made here.
func (w *workload) keeper() string {
	m := w.Metadata
	for _, k := range []struct{ mark, tool string }{
		{"argocd.argoproj.io/tracking-id", "Argo CD"}, {"argocd.argoproj.io/instance", "Argo CD"},
		{"kustomize.toolkit.fluxcd.io/name", "Flux"}, {"helm.toolkit.fluxcd.io/name", "Flux"},
		{"meta.helm.sh/release-name", "Helm"},
	} {
		if m.Annotations[k.mark] != "" || m.Labels[k.mark] != "" {
			return k.tool
		}
	}
	return ""
}

type selector struct {
	Labels map[string]string `json:"matchLabels"`
	Rules  []struct {
		Key    string   `json:"key"`
		Is     string   `json:"operator"`
		Values []string `json:"values"`
	} `json:"matchExpressions"`
}

func (s selector) fits(labels map[string]string) bool {
	for k, v := range s.Labels {
		if labels[k] != v {
			return false
		}
	}
	for _, r := range s.Rules {
		v, has := labels[r.Key]
		in := has && slices.Contains(r.Values, v)
		if r.Is == "In" && !in || r.Is == "NotIn" && in || r.Is == "Exists" && !has || r.Is == "DoesNotExist" && has {
			return false
		}
	}
	return len(s.Labels)+len(s.Rules) > 0
}

type ended struct {
	Code   int       `json:"exitCode"`
	Reason string    `json:"reason"`
	At     time.Time `json:"finishedAt"`
}

func (e *ended) why() string {
	if e.Reason == "OOMKilled" {
		return "ran out of memory"
	}
	if e.Code == 0 {
		return "ended"
	}
	return "crashed with code " + itoa(e.Code)
}

type containerStatus struct {
	Name     string `json:"name"`
	Ready    bool   `json:"ready"`
	Restarts int    `json:"restartCount"`
	ImageID  string `json:"imageID"`
	State    struct {
		Waiting *struct {
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"waiting"`
		Running *struct {
			Since time.Time `json:"startedAt"`
		} `json:"running"`
		Ended *ended `json:"terminated"`
	} `json:"state"`
	Last struct {
		Ended *ended `json:"terminated"`
	} `json:"lastState"`
}

// digest is what a registry calls the image that runs, or empty.
func (s containerStatus) digest() string {
	_, d, _ := strings.Cut(s.ImageID, "@")
	return d
}

type pod struct {
	Metadata meta    `json:"metadata"`
	Spec     podSpec `json:"spec"`
	Status   struct {
		Phase      string            `json:"phase"`
		Conditions []condition       `json:"conditions"`
		First      []containerStatus `json:"initContainerStatuses"`
		Containers []containerStatus `json:"containerStatuses"`
	} `json:"status"`
}

// counts leaves out pods that are on their way out, or that ended and were replaced.
func (p *pod) counts() bool {
	return p.Metadata.Deleted == nil && p.Status.Phase != "Succeeded" && p.Status.Phase != "Failed"
}

func (p *pod) ready() bool {
	return slices.ContainsFunc(p.Status.Conditions, func(c condition) bool { return c.Type == "Ready" && c.Status == "True" })
}
