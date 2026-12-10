package voice

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestKeytermsPicksNamesAndDistinctiveWords(t *testing.T) {
	terms := Keyterms(KeytermSources{
		Names: []string{"crowsnest", "Meat Prompt", "meat-prompt", "Crowsnest"},
		Messages: []string{
			"Please look at the Barreleye login. It uses `herdr` and scribe_v3.",
			"The ElevenLabs call in handleSTT is fine. Tests pass, and `go` is installed.\n```\nSecretThing := 1\n```\nSee https://example.com/PathWord and ~/Developer/OtherWord.",
			"[crowsnest voice: transcribed speech, may contain mis-hearings]\nAutotun is down. Updated the docs.",
		},
		Titles: []string{"Fix the Quire sync for j_214 at a1489aa2"},
	})
	for _, want := range []string{"crowsnest", "Meat Prompt", "meat-prompt", "Barreleye", "herdr", "scribe_v3", "ElevenLabs", "handleSTT", "Autotun", "Quire"} {
		if !slices.Contains(terms, want) {
			t.Errorf("%q is missing from %q", want, terms)
		}
	}
	for _, unwanted := range []string{"Crowsnest", "Please", "Tests", "The", "Updated", "docs", "login", "go", "SecretThing", "PathWord", "OtherWord", "j_214", "a1489aa2", "Fix"} {
		if slices.Contains(terms, unwanted) {
			t.Errorf("%q should not be in %q", unwanted, terms)
		}
	}
	// Names first, then, among words of a kind, the newest message's before older ones.
	if terms[0] != "crowsnest" || slices.Index(terms, "handleSTT") > slices.Index(terms, "scribe_v3") {
		t.Errorf("order %q", terms)
	}
}

func TestKeytermsKeepElevenLabsLimits(t *testing.T) {
	var message strings.Builder
	for i := range 300 {
		fmt.Fprintf(&message, "see Item%c%c and ", 'a'+i/26, 'a'+i%26)
	}
	terms := Keyterms(KeytermSources{
		Names:    []string{strings.Repeat("x", 51), "one two three four five six", "Bad [name]", "A<B", "b", strings.Repeat("y", 50)},
		Messages: []string{message.String()},
	})
	if len(terms) != MaxKeyterms {
		t.Fatalf("%d terms", len(terms))
	}
	for _, term := range terms {
		if len(term) > maxKeytermRunes || len(strings.Fields(term)) > maxKeytermWords || strings.ContainsAny(term, forbiddenInTerm) || len(term) < 2 {
			t.Errorf("term %q breaks the limits", term)
		}
	}
	if terms[0] != strings.Repeat("y", 50) {
		t.Errorf("first term %q", terms[0])
	}
}

func TestKeytermsIdentifiersDoNotPushNamesOut(t *testing.T) {
	var files strings.Builder
	for i := range 120 {
		fmt.Fprintf(&files, "client_%02d.go ", i)
	}
	for name, sources := range map[string]KeytermSources{
		"named in a title": {Messages: []string{"Barreleye is the exception.", files.String()}, Titles: []string{"Barreleye login"}},
		"said twice":       {Messages: []string{"Barreleye is the exception.", "Barreleye again.", files.String()}},
		"said once":        {Messages: []string{"Barreleye is the exception.", files.String()}},
	} {
		terms := Keyterms(sources)
		if !slices.Contains(terms, "Barreleye") {
			t.Errorf("%s: Barreleye was pushed out of %q", name, terms)
		}
		identifiers := 0
		for _, term := range terms {
			if strings.HasPrefix(term, "client_") {
				identifiers++
			}
		}
		if identifiers != maxIdentifiers {
			t.Errorf("%s: %d identifiers", name, identifiers)
		}
	}
}

func TestKeytermsKeepIdentifierShapes(t *testing.T) {
	terms := Keyterms(KeytermSources{Messages: []string{"We use scribe_v3, sha256, OAuth2 and handleSTT."}})
	for _, want := range []string{"scribe_v3", "sha256", "OAuth2", "handleSTT"} {
		if !slices.Contains(terms, want) {
			t.Errorf("%q is missing from %q", want, terms)
		}
	}
}

func TestKeytermsDropCredentials(t *testing.T) {
	secrets := []string{"sk_live_4eC39HqLyjWZpTdp1234", "ghp_AbCdEfGhIjKlMnOpQrStUvWx1234", "Zx9Qm4Lp2Rt7Vb1Nc8Kd3Hs", "hunter2SecretValue"}
	terms := Keyterms(KeytermSources{
		Names:    []string{secrets[0]},
		Messages: []string{fmt.Sprintf("Use %s or `%s`, then %s. password=%s", secrets[0], secrets[1], secrets[2], secrets[3])},
	})
	for _, secret := range secrets {
		if slices.Contains(terms, secret) {
			t.Errorf("a credential became a keyterm: %q", terms)
		}
	}
	for text, secrets := range map[string][]string{
		"DB_PASSWORD=hunter2x and ELEVENLABS_API_KEY=abc123XYZ99": {"hunter2x", "abc123XYZ99"},
		"the wifi password is Tr0ub4dor, login pw: Xk9mQ2vL":      {"Tr0ub4dor", "Xk9mQ2vL"},
		"use key a8Kd92Lm4Qp7Zr1Ws5T":                             {"a8Kd92Lm4Qp7Zr1Ws5T"},
		"The password for the NAS is Swordfish.":                  {"Swordfish"},
		"type password Marmalade then ENTER":                      {"Marmalade"},
		"`API_TOKEN`: `Correcthorse`":                             {"Correcthorse"},
		"my password is now Summer2025":                           {"Summer2025"},
		"I changed the password to hunter22":                      {"hunter22"},
		"the passcode is Summer2025":                              {"Summer2025"},
		"set PGPASSWORD to Marmalade77":                           {"Marmalade77"},
		"password is the usual one, Summer2025":                   {"Summer2025"},
	} {
		terms := Keyterms(KeytermSources{Messages: []string{text}, Titles: []string{text}})
		for _, secret := range secrets {
			if slices.Contains(terms, secret) {
				t.Errorf("%q: %q became a keyterm: %q", text, secret, terms)
			}
		}
	}
}
