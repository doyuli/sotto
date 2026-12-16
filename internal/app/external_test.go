package app

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"sotto/internal/translate"
)

func TestTranslationLaunch(t *testing.T) {
	// Forwarding must preserve command-like text and document formatting.
	// Cleaning up twice used to strip a second BOM or carriage return.
	original := os.Args
	t.Cleanup(func() { os.Args = original })
	long := strings.Repeat("🌏", translate.MaxInputRunes)
	for _, tc := range []struct{ name, input, want string }{
		{"flag", "--settings", "--settings"},
		{"paragraphs", "\ufeff中文\r\n\t\"$HOME\" = %s", "中文\n\t\"$HOME\" = %s"},
		{"single cleanup", "\ufeff\ufeffa\r\r\nb", "\ufeffa\r\nb"},
		{"long", "\ufeff" + long, long},
	} {
		t.Run(tc.name, func(t *testing.T) {
			os.Args = []string{"Sotto", "--translate-stdin"}
			args, err := launchArgs(os.Args[1:], strings.NewReader(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			var forwarded []string
			first := claimInstance(args, func() bool {
				forwarded = slices.Clone(os.Args[1:])
				return false
			})
			if first || !slices.Equal(os.Args, []string{"Sotto"}) {
				t.Fatal("second instance stayed open or left input for a relaunch")
			}
			for i, launch := range [][]string{args, forwarded} {
				if action := launchAction(launch, i == 1); action != "selection" {
					t.Fatalf("toolbar text triggered %q", action)
				}
				sel, err := stdinSelection(launch)(t.Context())
				text, status := selectionContent(sel, err, false, nil)
				if text != tc.want || status.Message != "" || !status.KeepSourceFocus || sel.Replacement != nil {
					t.Fatalf("unexpected toolbar result: length=%d, status=%+v", len(text), status)
				}
			}
		})
	}
}

func TestOversizedTranslationLaunch(t *testing.T) {
	// Both toolbars discard stderr. Show the normal size error, never a
	// truncated translation, including when the read ends inside a rune.
	for _, input := range []string{
		strings.Repeat("字", translate.MaxInputRunes+1),
		"x" + strings.Repeat("🌏", translate.MaxInputRunes+2),
		strings.Repeat("x", 1<<20),
	} {
		reader := strings.NewReader(input)
		args, err := launchArgs([]string{"--translate-stdin"}, reader)
		if err != nil {
			t.Fatal(err)
		}
		// Leaving bytes unread can block the extension's writer when Sotto stays resident.
		if reader.Len() != 0 {
			t.Fatalf("left %d oversized input bytes unread", reader.Len())
		}
		sel, err := stdinSelection(args)(t.Context())
		for _, minimal := range []bool{true, false} {
			text, status := selectionContent(sel, err, minimal, nil)
			if text != "" || status.Message != translate.UserMessage(translate.ErrInputLimit) {
				t.Fatalf("minimal=%t length=%d status=%+v", minimal, len(text), status)
			}
		}
	}
}

func TestLaunchAction(t *testing.T) {
	// Windows used to discard ordinary launches forwarded to a resident
	// instance, including one started by SnipDo.
	for _, tc := range []struct {
		args   []string
		second bool
		want   string
	}{
		{nil, false, ""},
		{nil, true, "panel"},
		{[]string{"--panel"}, false, "panel"},
		{[]string{"--settings"}, false, "settings"},
		{[]string{"--settings"}, true, "settings"},
		{[]string{stdinFlag, "--panel"}, true, "selection"},
		{[]string{stdinFlag}, true, "selection"},
	} {
		if got := launchAction(tc.args, tc.second); got != tc.want {
			t.Errorf("args=%q second=%t: got %q, want %q", tc.args, tc.second, got, tc.want)
		}
	}
}

func TestOtherLaunchesIgnoreStdin(t *testing.T) {
	for _, args := range [][]string{nil, {"--settings"}, {"--panel"}, {"--ocr", "image.png"}, {"--translate-stdin=literal"}} {
		got, err := launchArgs(args, iotest.ErrReader(io.ErrUnexpectedEOF))
		if err != nil || !slices.Equal(got, args) || launchAction(got, false) == "selection" {
			t.Fatalf("changed launch %v: %v", args, err)
		}
	}
}

func TestInvalidTranslationLaunch(t *testing.T) {
	for _, tc := range []struct {
		input io.Reader
		want  error
	}{
		{strings.NewReader("\ufeff \r\n"), translate.ErrEmptySource},
		{iotest.ErrReader(io.ErrUnexpectedEOF), io.ErrUnexpectedEOF},
		{strings.NewReader("\xff"), nil},
	} {
		args, err := launchArgs([]string{"--translate-stdin"}, tc.input)
		if args != nil || err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Fatalf("expected no translation and error %v, got %v, %v", tc.want, args, err)
		}
	}
	if _, err := launchArgs([]string{"--translate-stdin", "--panel"}, strings.NewReader("word")); err == nil {
		t.Fatal("accepted conflicting commands")
	}
}
