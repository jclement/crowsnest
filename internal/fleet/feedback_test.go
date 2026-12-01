package fleet

import (
	"slices"
	"strings"
	"testing"
)

// The dialog Claude draws on exit has no footer, so it was read as no dialog at all.
func TestDetectFeedbackDrafts(t *testing.T) {
	screen := fixture(t, "claude_2.1.332_feedback_drafts.txt")
	dialog := DetectDialog(screen)
	if !dialog.Present || !dialog.Feedback || dialog.Form || len(dialog.Options) != 3 {
		t.Fatalf("dialog = %+v", dialog)
	}
	notNow := dialog.Options[0]
	if notNow.Label != FeedbackNotNow || !notNow.Selected || notNow.Warning != "" || !slices.Equal(notNow.Keys, []string{"Enter"}) {
		t.Errorf("not now = %+v", notNow)
	}
	for _, option := range dialog.Options[1:] {
		if option.Selected || option.Warning == "" {
			t.Errorf("a Send option must not be selected and must carry a warning: %+v", option)
		}
	}

	moved := strings.Replace(strings.Replace(screen, "❯ Not now", "  Not now", 1), "  Send feedback with", "❯ Send feedback with", 1)
	if d := DetectDialog(moved); !d.Feedback || !slices.Equal(d.Options[0].Keys, []string{"up", "up", "Enter"}) {
		t.Errorf("cursor on the last option: %+v", d)
	}
	if _, menu, _ := strings.Cut(screen, "in /config.\n"); !DetectDialog(menu).Feedback {
		t.Error("not recognised with its heading scrolled off")
	}
}

func TestFeedbackDraftsLeftInView(t *testing.T) {
	screen := fixture(t, "claude_2.1.332_feedback_drafts.txt")
	for name, after := range map[string]string{
		"a shell prompt": "\n~/work %\n",
		"an input box":   "\n────────────────────\n❯ \n────────────────────\n",
	} {
		if DetectDialog(screen + after).Present {
			t.Errorf("a finished dialog above %s is still a dialog", name)
		}
	}
	if DetectDialog("  Feedback drafts\n\n  ❯ Not now\n    Something new\n").Feedback {
		t.Error("a menu with one known option was taken for the dialog")
	}
}
