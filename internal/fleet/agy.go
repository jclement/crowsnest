// agy's own prompts (DESIGN.md 20.2): Antigravity CLI has no hook for a permission request, so
// when it asks ("Allow creation of this file?") the question is on its screen and nowhere else.
// This file reads that screen so the browser can show the question and answer the safe choices.
//
// What agy 1.5.21 draws, seen live (fixtures real_agy_1.5.21_*):
//
//	Create file
//	──────────────
//	<path>  +6
//	   1  +  …
//	Reason: outside workspace
//
//	Allow creation of this file?
//	> 1. Yes, allow creation
//	  2. Yes, and always allow non-workspace access
//	  3. No, deny creation
//
//	  ↑/↓ Navigate · f full diff
//	esc to cancel
//
// A digit answers at once (no Enter), whatever the cursor is on; the arrows move a cursor that
// wraps from the last option to the first; "No" interrupts agy's turn ("Interrupted · What should
// Antigravity CLI do instead?"). All seen in a private tmux on 2026-12-02.
//
// Option 2 widens agy's permissions for every later request of the session, so crowsnest never
// offers it and never sends it (httpd refuses a key press that would): the human gives it in the
// terminal. And when the screen is not exactly the shape above (an option that is neither allow
// once, deny nor a widening one, or no single cursor), nothing is offered at all: a screen
// crowsnest misread must not be answered from the browser.

package fleet

import (
	"regexp"
	"strings"
)

// AgyPrompt is agy's permission prompt found on a screen.
type AgyPrompt struct {
	// Question is agy's own line above the options ("Allow creation of this file?").
	Question string `json:"question"`
	// Reason is agy's "Reason:" line without the label ("outside workspace"); "" when absent.
	Reason string `json:"reason,omitempty"`
	// Action is the heading of the request ("Create file"); "" when it could not be read.
	Action string `json:"action,omitempty"`
	// Subject is the first line under the heading's rule: the path or command asked about.
	Subject string `json:"subject,omitempty"`
	// Allow (once) and Deny are the safe answers, nil when the screen could not be read surely.
	// Their Keys are the whole answer: the option's digit.
	Allow *DialogOption `json:"allow,omitempty"`
	Deny  *DialogOption `json:"deny,omitempty"`
	// Withheld are the labels of options that widen permissions: never offered, never sent.
	Withheld []string `json:"withheld"`
}

var (
	// agyFooter is the hint line under agy's lists ("↑/↓ Navigate · f full diff", "↑/↓ Navigate ·
	// enter Confirm"). Claude and Codex draw no such line.
	agyFooter = regexp.MustCompile(`^↑/↓ Navigate\b`)
	// agyQuestion is the line just above a permission prompt's options.
	agyQuestion = regexp.MustCompile(`^Allow\b.*\?$`)
	// agyWidening marks an option that answers more than this one request.
	agyWidening = regexp.MustCompile(`(?i)\balways\b|\ball\b|non-workspace|don'?t ask|do not ask|for (this|the) session|every`)
	agyAllow    = regexp.MustCompile(`(?i)^yes\b`)
	agyDeny     = regexp.MustCompile(`(?i)^no\b|\bdeny\b`)
	agyReason   = regexp.MustCompile(`^Reason:\s*(.*)$`)
)

// hasAgyFooter reports whether one of the last few non-blank lines is agy's list hint.
func hasAgyFooter(lines []string) bool {
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < dialogFooterLines; i-- {
		if lines[i] == "" || isRule(lines[i]) {
			continue
		}
		seen++
		if agyFooter.MatchString(lines[i]) {
			return true
		}
	}
	return false
}

// agyPermission reads agy's permission prompt from lines (border-stripped) whose last numbered
// run is options, ending at line lastOption. ok is false when the screen is not that prompt. The
// options returned are the ones the browser may press: allow once and deny, or none when the
// screen was not read surely.
func agyPermission(lines []string, options []DialogOption, lastOption int) (prompt *AgyPrompt, offered []DialogOption, ok bool) {
	if len(options) == 0 || !hasAgyFooter(lines) {
		return nil, nil, false
	}
	first := lastOption - len(options) + 1
	question := previousNonBlank(lines, first)
	if question < 0 || !agyQuestion.MatchString(lines[question]) {
		return nil, nil, false
	}
	prompt = &AgyPrompt{Question: lines[question], Withheld: []string{}}
	prompt.Action, prompt.Subject, prompt.Reason = agyRequest(lines[:question])
	allow, deny, sure := classifyAgyOptions(options, prompt)
	if !sure {
		return prompt, []DialogOption{}, true
	}
	prompt.Allow, prompt.Deny = &allow, &deny
	return prompt, []DialogOption{allow, deny}, true
}

// classifyAgyOptions sorts the options into allow once, deny and widening ones (withheld, added
// to prompt.Withheld). sure is false unless exactly one option allows once, exactly one denies,
// every other option is a widening one, and exactly one option carries the cursor.
func classifyAgyOptions(options []DialogOption, prompt *AgyPrompt) (allow, deny DialogOption, sure bool) {
	allows, denies, cursors := 0, 0, 0
	for _, option := range options {
		if option.Selected {
			cursors++
		}
		switch {
		case agyWidening.MatchString(option.Label) || riskyLabel(option.Label) != "":
			prompt.Withheld = append(prompt.Withheld, option.Label)
		case agyDeny.MatchString(option.Label):
			deny, denies = agyAnswer(option), denies+1
		case agyAllow.MatchString(option.Label):
			allow, allows = agyAnswer(option), allows+1
		default:
			return DialogOption{}, DialogOption{}, false // an option crowsnest does not know
		}
	}
	return allow, deny, allows == 1 && denies == 1 && cursors == 1
}

// agyAnswer makes an option's Keys its digit alone: agy answers on the digit, and an Enter after
// it would land in the input box that comes back.
func agyAnswer(option DialogOption) DialogOption {
	option.Keys = []string{option.Key}
	return option
}

// agyRequest reads what is being asked from the lines above the question: the heading above the
// last rule ("Create file"), the first line under that rule (the path or command), and the
// "Reason:" line.
func agyRequest(lines []string) (action, subject, reason string) {
	rule := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if match := agyReason.FindStringSubmatch(lines[i]); match != nil && reason == "" {
			reason = strings.TrimSpace(match[1])
		}
		if isRule(lines[i]) {
			rule = i
			break
		}
	}
	if rule < 0 {
		return "", "", reason
	}
	if above := previousNonBlank(lines, rule); above >= 0 {
		action = lines[above]
	}
	for i := rule + 1; i < len(lines); i++ {
		if lines[i] != "" {
			subject = lines[i]
			break
		}
	}
	return action, subject, reason
}

// agyArrowMarker is the cursor agy draws in an unnumbered menu (its folder-trust question).
const agyArrowMarker = ">"
