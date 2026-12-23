package probe

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

func TestOutsideAsksAtItsOwnPace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		list := []Check{
			{Name: "beat", Every: 10 * time.Second, Timeout: time.Second, Target: Target{Kind: "heartbeat"}},
			{Name: "odd", Every: time.Minute, Timeout: time.Second, Target: Target{Kind: "tea"}},
		}
		o := NewOutside("outside", func() []Check { return list }, http.DefaultClient, nil)
		look := func() map[string]watch.Seen {
			got, err := o.Look(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			return got
		}
		if got := look(); len(got) != 0 {
			t.Errorf("nothing has answered yet: %+v", got)
		}
		got := look()
		if got["beat"].Result != rules.Good || got["odd"].Result != rules.Bad || got["beat"].Age != watch.Fresh {
			t.Errorf("%+v", got)
		}
		if got = look(); got["beat"].Age != watch.Judged {
			t.Errorf("the same answer twice: %+v", got)
		}
		time.Sleep(11 * time.Second)
		look()
		if got = look(); got["beat"].Age != watch.Fresh || got["odd"].Age != watch.Judged {
			t.Errorf("only the one that was due: %+v", got)
		}
		o.Again("odd")
		look()
		if got = look(); got["odd"].Age != watch.Fresh || len(o.Answers()) != 2 {
			t.Errorf("asked for at once: %+v", got)
		}
		list = list[:1]
		if got = look(); len(got) != 1 {
			t.Errorf("a check that was removed: %+v", got)
		}
	})
}
