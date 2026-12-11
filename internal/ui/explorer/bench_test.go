package explorer

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func bigIntro() *fakeIntro {
	f := sqliteLike()
	objs := make([]db.Object, 2000)
	for i := range objs {
		objs[i] = obj(db.ObjectTable, fmt.Sprintf("t%04d", i+1))
	}
	f.objects["main/main"] = objs
	return f
}

// expand2000 connects and expands the group of 2,000 tables, then renders one window.
func expand2000(f *fakeIntro) Model {
	m := started(f, "main")
	m, _ = press(m, "j", "l")
	_ = m.View(28, 35)
	return m
}

func TestExplorerExpand2000UnderOneSecond(t *testing.T) {
	t.Parallel()
	f := bigIntro()
	start := time.Now()
	m := expand2000(f)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("connect to expanded group took %v", d)
	}
	if got := text(m); !strings.Contains(got, "t0001") {
		t.Fatalf("group not expanded:\n%s", got)
	}
	m, _ = press(m, "/")
	start = time.Now()
	m, _ = press(m, "t")
	_ = m.View(28, 35)
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("one filter keystroke took %v", d)
	}
}

func BenchmarkExplorerExpand2000(b *testing.B) {
	f := bigIntro()
	for b.Loop() {
		m := expand2000(f)
		m, _ = press(m, "/", "t")
		_ = m.View(28, 35)
	}
}
