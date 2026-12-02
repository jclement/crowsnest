// Screen analysis: pure functions over the text of an agent's visible screen. They answer three
// questions the UI and the supervisor need without asking the agent anything:
//
//   - Is a dialog up, and what are its numbered options? (DESIGN.md 8.2.) herdr reports most
//     dialogs as `blocked`, but sometimes as idle or done, so the screen is checked as well.
//   - Is there a draft in the input box, typed at the terminal? (7.3.) agent.prompt appends to
//     whatever is there, so a send from the UI must not silently glue onto someone's half-typed
//     line. Placeholder "ghost" text is drawn dim and is ignored.
//   - What is the screen's hash? A key press from a dialog card carries the hash of the screen it
//     was rendered from, and is refused if the screen has changed since.
//
// These are heuristics over Claude Code's TUI (2.1.x), which is not a stable contract; the
// fixtures under testdata/screens pin the shapes they were written against.
package fleet

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ---- Screen hash ---------------------------------------------------------------------

// screenHashLength is how many hex characters of the SHA-256 are kept: 128 bits, far more than
// enough to tell two screens apart, and short enough to read in a log.
const screenHashLength = 32

// ScreenHash fingerprints a screen's plain text. Trailing spaces on each line and trailing blank
// lines are ignored, because terminals pad differently and neither changes what a person sees.
func ScreenHash(text string) string {
	sum := sha256.Sum256([]byte(normaliseScreen(text)))
	return hex.EncodeToString(sum[:])[:screenHashLength]
}

func normaliseScreen(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t\r")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// ---- Dialogs -------------------------------------------------------------------------

// Dialog is what DetectDialog found on a screen.
type Dialog struct {
	Present bool           `json:"present"`
	Options []DialogOption `json:"options"`
	// Form is set for screens a single digit cannot answer: several questions behind tabs, or
	// a multi-select list where digits toggle. The UI offers only "open terminal" for these.
	Form bool `json:"form"`
	// Warnings are risky phrases found anywhere in the dialog (rm -rf, force push, …); the UI
	// shows them as a badge. They never block an answer: the human is reading the real screen.
	Warnings []string `json:"warnings"`
	// Trust is set when the dialog is a folder-trust question (trust.go): whose, which folder,
	// and which option trusts it.
	Trust *TrustPrompt `json:"trust,omitempty"`
	// Feedback is set when it is Claude's "Feedback drafts" dialog (feedback.go).
	Feedback bool `json:"feedback,omitempty"`
	// Agy is set when the dialog is agy's own permission prompt (agy.go). Options then hold only
	// the answers the browser may press (allow once, deny), or none when the screen was not read
	// surely; the options that widen permissions are in Agy.Withheld and are never sent.
	Agy *AgyPrompt `json:"agy,omitempty"`
}

// DialogOption is one choice. Key is the digit to send for a numbered option; an option of an
// arrow-key menu (Claude's folder-trust question: "❯ No, exit / Yes, I trust this folder") has no
// digit, and Keys is the sequence that picks it from where the cursor is ("down", "Enter").
type DialogOption struct {
	Key      string   `json:"key"`
	Keys     []string `json:"keys,omitempty"`
	Label    string   `json:"label"`
	Selected bool     `json:"selected"`          // the highlighted (cursor) option
	Warning  string   `json:"warning,omitempty"` // set when the label itself is risky
}

// dialogFooterLines is how many of the last non-blank lines may hold the footer hint.
const dialogFooterLines = 4

var (
	// dialogFooter: Claude's "Enter to confirm · Esc to cancel", and Codex's "enter continue ·
	// esc back" (codex-cli 0.167, which drops the "to").
	dialogFooter = regexp.MustCompile(`(?i)enter to (select|confirm|submit)|esc to cancel|^enter (continue|confirm|select|submit)\b`)
	// keyPromptFooter: mise's yes/no prompt (2026.11), where single letters answer.
	keyPromptFooter = regexp.MustCompile(`^←/→ toggle\b.*\by/n/.*\bsubmit$`)
	// optionLine: an optional cursor marker, a number, "." or ")", then the label.
	optionLine = regexp.MustCompile(`^(?:([❯›>])\s*)?(\d{1,2})[.)]\s+(\S.*?)\s*$`)
	// formHints mark screens that one digit cannot answer.
	formTabs     = regexp.MustCompile(`[☐☒✔✓].*\bSubmit\b|^←.*→$`)
	formCheckbox = regexp.MustCompile(`^\[[ xX✔✓]\]\s`)
	// riskyPhrases are the front door's refuse/deny list, kept as warnings (DESIGN.md 8.2).
	riskyPhrases = []struct {
		pattern *regexp.Regexp
		label   string
	}{
		{regexp.MustCompile(`(?i)always allow|allow all|don'?t ask again|do not ask again`), "stops asking"},
		{regexp.MustCompile(`(?i)bypass ?permissions|dangerously`), "bypasses permissions"},
		{regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f|\brm\s+-[a-z]*f[a-z]*r`), "rm -rf"},
		{regexp.MustCompile(`(?i)push\s+(?:\S+\s+)*(?:--force\b|-f\b)|force[- ]push`), "force push"},
		{regexp.MustCompile(`(?i)git\s+reset\s+--hard|git\s+clean\s+-[a-z]*f`), "discards changes"},
		{regexp.MustCompile(`(?i)\bdrop\s+(table|database|schema)\b`), "drops data"},
	}
)

// DetectDialog reports whether text (a plain, ANSI-stripped screen) shows a dialog: one of the
// last four non-blank lines carries a footer hint ("Enter to select", "Esc to cancel", …) and a
// numbered option line exists. Both are required, so a numbered list in an agent's reply or a
// stray hint in scrollback is not mistaken for a dialog. One more guard: Claude hides its input
// box while a dialog is up, so options with a live input line below them are an agent's reply.
//
// The other kind is a prompt answered by a single letter (atKeyPrompt), which is a Form with no
// options: the human answers it in the terminal.
func DetectDialog(text string) Dialog {
	none := Dialog{Options: []DialogOption{}, Warnings: []string{}}
	lines := contentLines(text)
	if atKeyPrompt(lines) {
		return Dialog{Present: true, Form: true, Options: []DialogOption{}, Warnings: warningsIn(lines)}
	}
	if dialog, ok := feedbackDialog(lines); ok {
		return dialog // it has no footer
	}
	if !footerNearEnd(lines) {
		return none
	}
	options, lastOption := lastOptionRun(lines)
	if len(options) == 0 {
		options, lastOption = arrowMenu(lines)
	}
	if len(options) == 0 || findInputLine(lines) > lastOption {
		return none
	}
	if prompt, offered, ok := agyPermission(lines, options, lastOption); ok {
		return Dialog{Present: true, Options: offered, Warnings: warningsIn(withoutLabels(lines, prompt.Withheld)), Agy: prompt}
	}
	return Dialog{Present: true, Options: options, Form: isForm(lines), Warnings: warningsIn(lines), Trust: detectTrust(lines, options)}
}

// withoutLabels drops the option lines whose label is one of labels, so that an option crowsnest
// withholds (and the human cannot press from the browser) does not raise a warning about itself.
func withoutLabels(lines, labels []string) []string {
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if match := optionLine.FindStringSubmatch(line); match != nil && slices.Contains(labels, match[3]) {
			continue
		}
		kept = append(kept, line)
	}
	return kept
}

// atKeyPrompt reports whether the screen ends at mise's yes/no prompt. A `claude` that is a mise
// shim asks "mise config files in … are not trusted. Trust them? Yes No All" before Claude
// starts, while herdr already calls the agent ready. Anything typed there answers it: a brief
// ("[crowsnest job …") reached its n, refused, lost its start and was never submitted, and a text
// with a y or an a first would have trusted the folder's config. Only the last line counts: mise
// removes the footer once answered, and a quoted one has the agent's input box below it.
func atKeyPrompt(lines []string) bool {
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i] != "" {
			return keyPromptFooter.MatchString(lines[i])
		}
	}
	return false
}

// contentLines splits a screen into lines with box borders and surrounding space removed.
func contentLines(text string) []string {
	raw := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		lines = append(lines, stripBorders(line))
	}
	return lines
}

// stripBorders removes a leading and trailing box-drawing border ("│ … │") and spaces.
func stripBorders(line string) string {
	line = strings.TrimSpace(line)
	line = strings.TrimSpace(strings.TrimPrefix(line, "│"))
	line = strings.TrimSpace(strings.TrimSuffix(line, "│"))
	return line
}

func footerNearEnd(lines []string) bool {
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < dialogFooterLines; i-- {
		if lines[i] == "" || isRule(lines[i]) {
			continue
		}
		seen++
		if dialogFooter.MatchString(lines[i]) || agyFooter.MatchString(lines[i]) {
			return true
		}
	}
	return false
}

// lastOptionRun returns the last run of options numbered 1, 2, 3, … on the screen. Lines between
// options (descriptions under a choice) are allowed; a restart at 1 begins a new run, so an
// earlier numbered list in the agent's output does not leak into the dialog's options.
// It also returns the index of the run's last line (-1 when there is none).
func lastOptionRun(lines []string) ([]DialogOption, int) {
	var run []DialogOption
	last := -1
	for index, line := range lines {
		match := optionLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		key, label := match[2], match[3]
		switch {
		case key == "1":
			run = run[:0]
		case len(run) == 0 || key != itoa(len(run)+1):
			continue // out of sequence: not part of a dialog's option list
		}
		run = append(run, DialogOption{Key: key, Label: label, Selected: match[1] != "", Warning: riskyLabel(label)})
		last = index
	}
	return append([]DialogOption{}, run...), last
}

func itoa(n int) string { return strconv.Itoa(n) }

// arrowMenu reads an unnumbered menu answered with the arrow keys and Enter: the block of short
// lines just above the footer, exactly one of them marked with the cursor (❯). Each option's
// Keys move the cursor to it and press Enter. It returns the options and the menu's last line.
func arrowMenu(lines []string) ([]DialogOption, int) {
	end := len(lines) - 1
	// agy draws its cursor as ">" (Claude's is "❯"); it is taken only under agy's own footer, where
	// no Claude input line ("> …") can be.
	marker := "❯"
	if hasAgyFooter(lines) {
		marker = agyArrowMarker
	}
	for end >= 0 && (lines[end] == "" || isRule(lines[end]) || dialogFooter.MatchString(lines[end]) || agyFooter.MatchString(lines[end])) {
		end--
	}
	if end < 1 {
		return nil, -1
	}
	start := end
	for start > 0 && lines[start-1] != "" && !isRule(lines[start-1]) {
		start--
	}
	block := lines[start : end+1]
	if len(block) < 2 || len(block) > 9 {
		return nil, -1
	}
	selected := -1
	labels := make([]string, len(block))
	for i, line := range block {
		label, marked := strings.CutPrefix(line, marker)
		label = strings.TrimSpace(label)
		if label == "" || len([]rune(label)) > 80 || optionLine.MatchString(line) {
			return nil, -1
		}
		if marked {
			if selected >= 0 {
				return nil, -1
			}
			selected = i
		}
		labels[i] = label
	}
	if selected < 0 {
		return nil, -1
	}
	return menuOptions(labels, selected), end
}

// menuOptions are an arrow-key menu's options: each one's Keys move the cursor from selected to
// it and press Enter.
func menuOptions(labels []string, selected int) []DialogOption {
	options := make([]DialogOption, 0, len(labels))
	for i, label := range labels {
		var keys []string
		for range max(0, i-selected) {
			keys = append(keys, "down")
		}
		for range max(0, selected-i) {
			keys = append(keys, "up")
		}
		keys = append(keys, "Enter")
		options = append(options, DialogOption{Label: label, Keys: keys, Selected: i == selected, Warning: riskyLabel(label)})
	}
	return options
}

func isForm(lines []string) bool {
	for _, line := range lines {
		if formTabs.MatchString(line) {
			return true
		}
		if match := optionLine.FindStringSubmatch(line); match != nil && formCheckbox.MatchString(match[3]) {
			return true
		}
	}
	return false
}

func riskyLabel(label string) string {
	for _, risky := range riskyPhrases {
		if risky.pattern.MatchString(label) {
			return risky.label
		}
	}
	return ""
}

// warningsIn lists each risky phrase found on the screen once, in table order.
func warningsIn(lines []string) []string {
	joined := strings.Join(lines, "\n")
	warnings := []string{}
	for _, risky := range riskyPhrases {
		if risky.pattern.MatchString(joined) {
			warnings = append(warnings, risky.label)
		}
	}
	return warnings
}

// ---- Drafts --------------------------------------------------------------------------

// Draft is what DetectDraft found in the agent's input box.
type Draft struct {
	// InputFound is false when no input box is visible (a dialog, a full-screen view, a shell);
	// then Present says nothing.
	InputFound bool   `json:"input_found"`
	Present    bool   `json:"present"`
	Text       string `json:"text"`
}

// promptMarkers start Claude's input line: "❯" in 2.x, ">" inside the older bordered box.
var promptMarkers = []string{"❯", ">"}

// DetectDraft finds the input box in an ANSI screen and returns the text typed into it. The
// input line is a prompt marker directly under a horizontal rule (Claude draws one above the
// box); its text, and any continuation lines down to the next rule, count as draft unless drawn
// dim or grey, which is how placeholder suggestions are shown. A lone reverse-video cell is the
// cursor and does not by itself make a draft.
func DetectDraft(ansiScreen string) Draft {
	lines := parseANSI(ansiScreen)
	plain := make([]string, len(lines))
	for i, line := range lines {
		plain[i] = stripBorders(line.plain())
	}
	start := findInputLine(plain)
	if start < 0 {
		return Draft{}
	}
	var parts []string
	for i := start; i < len(lines); i++ {
		if i > start && isRule(plain[i]) {
			break
		}
		cells := lines[i].cells
		if i == start {
			cells = afterMarker(cells)
		}
		if text := typedText(cells); text != "" {
			parts = append(parts, text)
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	return Draft{InputFound: true, Present: text != "", Text: text}
}

// findInputLine returns the index of the last prompt line that sits right under a rule, or -1.
// lines are border-stripped plain lines.
func findInputLine(lines []string) int {
	for i := len(lines) - 1; i > 0; i-- {
		if !hasPromptMarker(lines[i]) || optionLine.MatchString(lines[i]) {
			continue
		}
		if above := previousNonBlank(lines, i); above >= 0 && isRule(lines[above]) {
			return i
		}
	}
	return -1
}

func hasPromptMarker(plain string) bool {
	for _, marker := range promptMarkers {
		if plain == marker || strings.HasPrefix(plain, marker+" ") || strings.HasPrefix(plain, marker+" ") {
			return true
		}
	}
	return false
}

func previousNonBlank(lines []string, index int) int {
	for i := index - 1; i >= 0; i-- {
		if lines[i] != "" {
			return i
		}
	}
	return -1
}

// isRule reports whether a line is a horizontal rule: at least ten box-drawing dashes, with
// optional corners (╭─…─╮, ╰─…─╯).
func isRule(line string) bool {
	trimmed := strings.Trim(line, "╭╮╰╯┌┐└┘├┤ ")
	return strings.Count(trimmed, "─") >= 10 && strings.Trim(trimmed, "─") == ""
}

// afterMarker drops the cells up to and including the prompt marker and its border.
func afterMarker(cells []styledCell) []styledCell {
	for i, cell := range cells {
		for _, marker := range promptMarkers {
			if string(cell.r) == marker {
				return cells[i+1:]
			}
		}
	}
	return cells
}

// typedText keeps the characters a person typed: not dim, not grey, borders removed. Reverse
// video cells (the drawn cursor) count only when other typed text is present.
func typedText(cells []styledCell) string {
	var typed, withCursor strings.Builder
	for _, cell := range cells {
		if cell.ghost() {
			continue
		}
		withCursor.WriteRune(cell.r)
		if !cell.inverse {
			typed.WriteRune(cell.r)
		}
	}
	if strings.TrimSpace(stripBorders(typed.String())) == "" {
		return ""
	}
	return stripBorders(withCursor.String())
}
