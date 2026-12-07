//go:build windows

package ocr

import (
	"context"
	"errors"
	"testing"
)

func TestCanceledWinRTEntryDoesNotRenewResource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := &idleRequest{}
	if _, err := recognizeWinRT(ctx, nil, "", request); !errors.Is(err, context.Canceled) || request.usedWinRT {
		t.Fatalf("canceled entry renewed an unused worker: %v", err)
	}
}
