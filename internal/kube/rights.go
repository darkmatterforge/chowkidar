package kube

import (
	"context"
	"net/http"
	"sync"
	"time"
)

const askAgain = 5 * time.Minute // what a token may do seldom changes

// rights remembers what the token may do.
type rights struct {
	at  time.Time
	may map[string]bool // by kind and namespace; "" for all of them
}

// may asks the cluster which kinds of app this token can change, so the buttons that
// would only fail aren't shown.
func (c *Cluster) may(ctx context.Context) func(k kind, namespace string) bool {
	c.mu.Lock()
	r := c.rights
	c.mu.Unlock()
	if time.Since(r.at) > askAgain {
		if fresh, ok := c.review(ctx); ok {
			r = rights{time.Now(), fresh}
			c.mu.Lock()
			c.rights = r
			c.mu.Unlock()
		}
	}
	return func(k kind, namespace string) bool {
		if len(c.set.Namespaces) == 0 {
			namespace = ""
		}
		yes, known := r.may[string(k)+" "+namespace]
		return yes || !known // when in doubt, trying says why not
	}
}

func (c *Cluster) review(ctx context.Context) (map[string]bool, bool) {
	places := c.set.Namespaces
	if len(places) == 0 {
		places = []string{""}
	}
	var mu sync.Mutex
	var all sync.WaitGroup
	out, ok := map[string]bool{}, true
	for _, place := range places {
		for _, k := range kinds {
			all.Go(func() {
				var got struct{ Status struct{ Allowed bool } }
				err := c.api.ask(
					ctx,
					http.MethodPost,
					"/apis/authorization.k8s.io/v1/selfsubjectaccessreviews",
					"application/json",
					map[string]any{
						"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview",
						"spec": map[string]any{
							"resourceAttributes": map[string]string{
								"namespace": place,
								"verb":      "patch",
								"group":     "apps",
								"resource":  string(k) + "s",
							},
						},
					},
					&got,
				)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					ok = false
					return
				}
				out[string(k)+" "+place] = got.Status.Allowed
			})
		}
	}
	all.Wait()
	return out, ok
}
