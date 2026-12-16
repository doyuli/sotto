package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"sotto/internal/selection"
	"sotto/internal/translate"
)

const stdinFlag = "--translate-stdin"

func stdinLaunch(args []string) bool {
	return len(args) > 0 && args[0] == stdinFlag
}

// A real launch accepts only the flag. Add its payload in memory so both
// cold starts and forwarded launches use exactly the same selection path.
func launchArgs(args []string, stdin io.Reader) ([]string, error) {
	if !stdinLaunch(args) {
		return args, nil
	}
	if len(args) != 1 {
		return nil, fmt.Errorf("%s does not accept arguments", stdinFlag)
	}
	const maxBytes = translate.MaxInputRunes*utf8.UTFMax + len("\ufeff")
	data, err := io.ReadAll(io.LimitReader(stdin, int64(maxBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("read translation input: %w", err)
	}
	// Extensions don't display stderr. Forward the limit error without the
	// oversized payload, even if the bounded read split a UTF-8 sequence.
	if len(data) > maxBytes {
		// Keep consuming the pipe so the extension finishes writing even though
		// the payload is discarded. Otherwise its writer can block indefinitely
		// when a cold-launched Sotto stays resident.
		_, _ = io.Copy(io.Discard, stdin)
		return args, nil
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("translation input must be UTF-8")
	}
	text := string(data)
	if strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")) == "" {
		return nil, translate.ErrEmptySource
	}
	return []string{stdinFlag, text}, nil
}

// MyGo forwards os.Args[1:] over the existing single-instance connection.
// Consume the one-shot flag before the UI starts so updates can't replay it.
func claimInstance(args []string, lock func() bool) bool {
	if stdinLaunch(args) {
		program := os.Args[0]
		os.Args = append([]string{program}, args...)
		defer func() { os.Args = []string{program} }()
	}
	return lock()
}

func (a *application) handleLaunch(args []string, second bool) {
	switch launchAction(args, second) {
	case "selection":
		a.startEntryWithSelection("selection", stdinSelection(args))
	case "settings":
		a.showSettings(nil)
	case "panel":
		a.startEntry("panel")
	}
}

func launchAction(args []string, second bool) string {
	switch {
	case stdinLaunch(args):
		// Forwarded text can itself be a flag. Never interpret it as a command.
		return "selection"
	case slices.Contains(args, "--settings"):
		return "settings"
	case second || slices.Contains(args, "--panel"):
		return "panel"
	default:
		return "" // A normal cold start stays in the tray.
	}
}

func stdinSelection(args []string) func(context.Context) (selection.Selection, error) {
	return func(context.Context) (selection.Selection, error) {
		sel := selection.Selection{Via: "stdin"}
		if len(args) < 2 {
			// The bounded reader discarded an oversized selection.
			return sel, translate.ErrInputLimit
		}
		sel.Text = args[1]
		return sel, nil
	}
}
