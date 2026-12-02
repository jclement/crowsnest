package doctor

import "testing"

// Log lines in agy 1.5.21's shape. The account is invented: a real log names the user's.
const (
	agyLogStart    = "I1202 08:41:49.062532     196 server.go:5340] Auth succeeded, refreshing features and managers\n"
	agyLogNotYet   = "E1202 08:41:49.062911     212 errorreport.go:282] error getting token source: You are not logged into Antigravity.\n"
	agyLogSignedIn = "I1202 08:41:49.082926       1 server_oauth.go:226] OAuth: authenticated successfully as someone@example.invalid\n"
)

// A signed-in start logs "not logged into" while its caches warm up and "authenticated" after;
// a signed-out start only the first. Whichever comes last says it.
func TestAgySignedInFromLog(t *testing.T) {
	cases := []struct {
		name string
		log  string
		want *bool
	}{
		{"signed in: not logged in at start-up, then authenticated", agyLogStart + agyLogNotYet + agyLogNotYet + agyLogSignedIn, ptrBool(true)},
		{"signed out: never authenticated", agyLogStart + agyLogNotYet, ptrBool(false)},
		{"signed out later in the run", agyLogSignedIn + agyLogNotYet, ptrBool(false)},
		{"says nothing", agyLogStart, nil},
		{"empty", "", nil},
	}
	for _, tc := range cases {
		got := AgySignedInFromLog([]byte(tc.log))
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, deref(got), deref(tc.want))
		}
	}
}

func ptrBool(value bool) *bool { return &value }

func deref(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}
