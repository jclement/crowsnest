// Claude Code's "Feedback drafts" dialog (seen on 2.1.332): drawn when Claude exits with feedback
// it drafted and nobody has sent. It waits, so the pane never gets back to its shell, and it has
// no footer hint, so the general detector cannot see it: a restart failed on it, and the messages
// sent afterwards were typed into it.
//
// Sending is the human's decision. The one answer crowsnest ever gives by itself is "Not now",
// and only to a dialog its own exit brought up (internal/orch/exit.go).

package fleet

import (
	"slices"
	"strings"
)

const (
	feedbackHeading = "Feedback drafts"
	// FeedbackNotNow is the option that sends nothing.
	FeedbackNotNow = "Not now"
	// feedbackWarning marks the options that send something.
	feedbackWarning = "sends to Anthropic"
)

// feedbackOptions are the dialog's choices. The line under the last one only describes it.
var feedbackOptions = []string{FeedbackNotNow, "Send feedback, report only", "Send feedback with transcript"}

// feedbackDialog reads the dialog from border-stripped lines: as the last block on the screen,
// its options with the cursor on exactly one, and either its heading above or all of its options
// (a long draft pushes the heading off a short pane). Anything after that block (an input box, a
// shell prompt) means it is over and only left in view.
func feedbackDialog(lines []string) (Dialog, bool) {
	end := len(lines) - 1
	for end >= 0 && lines[end] == "" {
		end--
	}
	start := end
	for start > 0 && lines[start-1] != "" {
		start--
	}
	if end < 0 {
		return Dialog{}, false
	}
	var labels []string
	selected := -1
	for i, line := range lines[start : end+1] {
		label, marked := strings.CutPrefix(line, "❯")
		label = strings.TrimSpace(label)
		if !slices.Contains(feedbackOptions, label) {
			if i == 0 || marked {
				return Dialog{}, false // not this menu
			}
			continue // the description under an option
		}
		if marked {
			if selected >= 0 {
				return Dialog{}, false
			}
			selected = len(labels)
		}
		labels = append(labels, label)
	}
	known := slices.Contains(lines[:start], feedbackHeading) || slices.Equal(labels, feedbackOptions)
	if !known || selected < 0 || len(labels) < 2 || !slices.Contains(labels, FeedbackNotNow) {
		return Dialog{}, false
	}
	options := menuOptions(labels, selected)
	for i := range options {
		if options[i].Label != FeedbackNotNow {
			options[i].Warning = feedbackWarning
		}
	}
	return Dialog{Present: true, Feedback: true, Options: options, Warnings: []string{feedbackWarning}}, true
}
