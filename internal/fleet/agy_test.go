package fleet

import (
	"strings"
	"testing"
)

// agy's permission prompt (seen live, 1.5.21): only allow once and deny are offered, each answered
// by its digit alone; "always allow non-workspace access" is withheld and raises no warning.
func TestAgyPermissionPrompt(t *testing.T) {
	for _, name := range []string{"real_agy_1.5.21_permission.txt", "real_agy_1.5.21_permission_cursor3.txt"} {
		t.Run(name, func(t *testing.T) {
			dialog := DetectDialog(fixture(t, name))
			if !dialog.Present || dialog.Agy == nil {
				t.Fatalf("agy's permission prompt not recognised: %+v", dialog)
			}
			agy := dialog.Agy
			if agy.Question != "Allow creation of this file?" || agy.Reason != "outside workspace" || agy.Action != "Create file" {
				t.Errorf("question %q, reason %q, action %q", agy.Question, agy.Reason, agy.Action)
			}
			if !strings.Contains(agy.Subject, "walk.md") && !strings.Contains(agy.Subject, "note3.txt") {
				t.Errorf("subject = %q", agy.Subject)
			}
			if agy.Allow == nil || agy.Allow.Label != "Yes, allow creation" || strings.Join(agy.Allow.Keys, " ") != "1" {
				t.Errorf("allow = %+v", agy.Allow)
			}
			if agy.Deny == nil || agy.Deny.Label != "No, deny creation" || strings.Join(agy.Deny.Keys, " ") != "3" {
				t.Errorf("deny = %+v", agy.Deny)
			}
			if len(agy.Withheld) != 1 || !strings.Contains(agy.Withheld[0], "always allow") {
				t.Errorf("withheld = %v", agy.Withheld)
			}
			if len(dialog.Options) != 2 || dialog.Options[0].Key != "1" || dialog.Options[1].Key != "3" {
				t.Errorf("offered options = %+v", dialog.Options)
			}
			for _, option := range dialog.Options {
				if strings.Contains(option.Label, "always") {
					t.Errorf("the widening option is offered: %+v", option)
				}
			}
			if len(dialog.Warnings) != 0 {
				t.Errorf("warnings = %v (the withheld option must not warn about itself)", dialog.Warnings)
			}
			if dialog.Trust != nil || dialog.Form {
				t.Errorf("trust %+v, form %v", dialog.Trust, dialog.Form)
			}
		})
	}
}

// A screen that is not exactly agy's shape is shown but not answered: no options at all.
func TestAgyPermissionUnsure(t *testing.T) {
	base := fixture(t, "real_agy_1.5.21_permission.txt")
	cases := map[string]string{
		"no cursor":      strings.Replace(base, "> 1. Yes, allow creation", "  1. Yes, allow creation", 1),
		"two cursors":    strings.Replace(base, "  3. No, deny creation", "> 3. No, deny creation", 1),
		"unknown option": strings.Replace(base, "  3. No, deny creation", "  3. Tell Antigravity what to do instead", 1),
		"two allows":     strings.Replace(base, "  3. No, deny creation", "  3. No, deny creation\n  4. Yes, allow it", 1),
	}
	for name, screen := range cases {
		t.Run(name, func(t *testing.T) {
			dialog := DetectDialog(screen)
			if !dialog.Present || dialog.Agy == nil {
				t.Fatalf("not recognised: %+v", dialog)
			}
			if len(dialog.Options) != 0 || dialog.Agy.Allow != nil || dialog.Agy.Deny != nil {
				t.Errorf("an unsure screen offered answers: options %+v, allow %+v, deny %+v", dialog.Options, dialog.Agy.Allow, dialog.Agy.Deny)
			}
		})
	}
}

// agy's idle screen and the screen after a refusal are not dialogs, even with a numbered list in
// the agent's reply.
func TestAgyNotADialog(t *testing.T) {
	for _, name := range []string{"real_agy_1.5.21_idle.txt", "real_agy_1.5.21_declined.txt"} {
		if dialog := DetectDialog(fixture(t, name)); dialog.Present {
			t.Errorf("%s: read as a dialog: %+v", name, dialog)
		}
	}
}

// Other agents' dialogs are not agy's.
func TestAgyPromptNotOtherDialogs(t *testing.T) {
	for _, name := range []string{"claude_permission_bash.txt", "claude_question_single.txt", "claude_permission_boxed.txt", "claude_trust.txt"} {
		if dialog := DetectDialog(fixture(t, name)); dialog.Agy != nil {
			t.Errorf("%s: read as agy's prompt: %+v", name, dialog.Agy)
		}
	}
	dialog := DetectDialog(StripANSI(fixture(t, "real_codex_0.167_approval.ansi")))
	if dialog.Agy != nil {
		t.Errorf("Codex's approval read as agy's prompt: %+v", dialog.Agy)
	}
}

// agy's folder-trust question: an unnumbered menu with ">" as the cursor, under agy's footer.
func TestTrustPromptRealAgy(t *testing.T) {
	dialog := DetectDialog(fixture(t, "real_agy_1.5.21_trust.txt"))
	trust := dialog.Trust
	if !dialog.Present || trust == nil {
		t.Fatalf("agy's trust prompt not recognised: %+v", dialog)
	}
	if trust.Engine != TrustAgy {
		t.Errorf("engine = %q", trust.Engine)
	}
	if trust.Folder != "/private/tmp/example-project/repo" {
		t.Errorf("folder = %q", trust.Folder)
	}
	if trust.Allow.Label != "Yes, I trust this folder" || strings.Join(trust.Allow.Keys, " ") != "Enter" {
		t.Errorf("allow = %+v", trust.Allow)
	}
	if trust.Deny.Label != "No, exit" || strings.Join(trust.Deny.Keys, " ") != "down Enter" {
		t.Errorf("deny = %+v", trust.Deny)
	}
}
