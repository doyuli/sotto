package selection

import (
	"context"
	"errors"
	"testing"
)

func TestMacDismissBeforeDeferredRead(t *testing.T) {
	// Dismissal can race a scheduled text action. Only one path owns AX.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	release := cfRelease
	t.Cleanup(func() { cfRelease = release })
	released := 0
	cfRelease = func(node uintptr) { released++ }
	for _, dismiss := range []bool{true, false} {
		target := macReplacementTarget{focus: 1, window: 2}
		deferred := &DeferredSelection{Read: func(context.Context) (Selection, error) { t.Fatal("copied after dismissal"); return Selection{}, nil }}
		pending := target.deferSelection(macSource{}, deferred)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if dismiss {
			pending.Close()
		}
		if _, err := deferred.Read(ctx); !errors.Is(err, ErrSourceChanged) && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		pending.Close()
		if released != 2 {
			t.Fatalf("released %d objects", released)
		}
		released = 0
	}
}
