package docker

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestUsage(t *testing.T) {
	at := time.Now()
	was := spent{uint64(time.Second), at}
	if got := was.until(spent{uint64(4 * time.Second), at.Add(6 * time.Second)}); got != 50 {
		t.Errorf("3 seconds of work in 6 is 50%%, not %v", got)
	}
	if (spent{}).until(was) != -1 || was.until(spent{0, at.Add(time.Second)}) != -1 {
		t.Error("a first look, or a container that started again, has no figure yet")
	}
	if got := used(container.MemoryStats{Usage: 100, Stats: map[string]uint64{"inactive_file": 30}}); got != 70 {
		t.Errorf("the file cache isn't use: %v", got)
	}
}
