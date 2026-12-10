// Keyterms: the hint words sent with a recording so ElevenLabs hears "Barreleye" rather than
// "barrel eye". They are picked from what crowsnest already knows (names, recent messages, job
// titles) by spelling alone: no model call. The words leave this machine for ElevenLabs, so
// anything token-shaped is dropped first, and neither the words nor their sources are ever logged.

package voice

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jclement/crowsnest/internal/redact"
)

// The limits ElevenLabs puts on the `keyterms` field of POST /v1/speech-to-text, read from the API
// reference on 2026-12-10: at most 1000 terms, each at most 50 characters and 5 words, without
// < > { } [ ] \. Sending any costs 20% more per recording, and more than 100 bills at least
// 20 seconds per request, so crowsnest stops at 100.
const (
	MaxKeyterms     = 100
	maxKeytermRunes = 50
	maxKeytermWords = 5
	forbiddenInTerm = `<>{}[]\`
)

// KeytermSources is what the terms are picked from. The order of the fields is the order of
// preference when there are more than MaxKeyterms.
type KeytermSources struct {
	// Names are used whole: agents' names, projects' names and slugs.
	Names []string
	// Messages are the conversation the dictation goes into, oldest first; only their
	// distinctive words are used, the newest message's first.
	Messages []string
	// Titles are job titles; only their distinctive words are used.
	Titles []string
}

// Keyterms picks the hint words for one recording, de-duplicated without regard to case and
// within ElevenLabs' limits.
func Keyterms(sources KeytermSources) []string {
	list := &termList{seen: map[string]bool{}}
	for _, name := range sources.Names {
		list.add(name)
	}
	newestFirst := slices.Clone(sources.Messages)
	slices.Reverse(newestFirst)
	list.addDistinctive(newestFirst)
	list.addDistinctive(sources.Titles)
	return list.terms
}

type termList struct {
	terms []string
	seen  map[string]bool
}

func (l *termList) add(term string) {
	term = strings.Join(strings.Fields(term), " ")
	key := strings.ToLower(term)
	switch {
	case len(l.terms) >= MaxKeyterms, l.seen[key]:
	case utf8.RuneCountInString(term) < 2 || utf8.RuneCountInString(term) > maxKeytermRunes:
	case len(strings.Fields(term)) > maxKeytermWords || strings.ContainsAny(term, forbiddenInTerm):
	case redact.String(term) != term:
	default:
		l.seen[key] = true
		l.terms = append(l.terms, term)
	}
}

var (
	codeBlocks = regexp.MustCompile("(?s)```.*?(```|$)")
	codeSpans  = regexp.MustCompile("`([^`\n]+)`")
	// notSpeech is what nobody says aloud: crowsnest's own headers, URLs, addresses and paths.
	notSpeech = regexp.MustCompile(`\[crowsnest[^\]\n]*\]|\b[a-z][a-z0-9+.-]*://\S+|\S+@\S+|\S*[/\\]\S*`)
	word      = regexp.MustCompile(`[\p{L}\p{N}_]+(?:[.'’-][\p{L}\p{N}_]+)*`)
	// idLike are commit hashes, crowsnest and herdr ids, versions, sizes and plain numbers.
	idLike = regexp.MustCompile(`(?i)^([0-9a-f]*[0-9][0-9a-f]*|[a-z]{1,2}_?[0-9]+|v?[0-9]+([._-][0-9]+)*[a-z]{0,3})$`)
)

// addDistinctive adds the words of texts that are likely to be misheard: identifiers, acronyms,
// camelCase, words in backticks and capitalised words. A word capitalised only because it opens a
// sentence is weaker evidence, so those come after all the others.
func (l *termList) addDistinctive(texts []string) {
	var strong, weak []string
	lowercase := map[string]bool{} // words also written in lower case: ordinary words
	for _, text := range texts {
		text = codeBlocks.ReplaceAllString(redact.String(text), "\n")
		for _, span := range codeSpans.FindAllStringSubmatch(text, -1) {
			if code := span[1]; word.FindString(code) == code && distinctiveShape(code) {
				strong = append(strong, code)
			}
		}
		text = notSpeech.ReplaceAllString(codeSpans.ReplaceAllString(text, " "), " ")
		for _, at := range word.FindAllStringIndex(text, -1) {
			token := strings.TrimSuffix(strings.TrimSuffix(text[at[0]:at[1]], "'s"), "’s")
			first, size := utf8.DecodeRuneInString(token)
			switch {
			case !distinctiveShape(token):
			case strings.ContainsAny(token, "_.") || hasInnerUpper(token) || strings.IndexFunc(token, unicode.IsDigit) >= 0:
				strong = append(strong, token)
			case !unicode.IsUpper(first):
				lowercase[token] = true
			case !opensSentence(text[:at[0]]):
				strong = append(strong, token)
			case !hasOrdinaryEnding(token[size:]):
				weak = append(weak, token)
			}
		}
	}
	for _, term := range strong {
		l.add(term)
	}
	for _, term := range weak {
		if !lowercase[strings.ToLower(term)] {
			l.add(term)
		}
	}
}

// distinctiveShape rules out what is never worth hinting: short words, numbers and ids, long
// letter-and-digit runs (which may be credentials), contractions and common words.
func distinctiveShape(token string) bool {
	length := utf8.RuneCountInString(token)
	digits := 0
	for _, r := range token {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return length >= 3 && length <= maxKeytermRunes &&
		strings.IndexFunc(token, unicode.IsLetter) >= 0 &&
		(length < 20 || digits < 3) &&
		!idLike.MatchString(token) &&
		!strings.ContainsAny(token, "'’") &&
		!commonWords[strings.ToLower(token)]
}

func hasInnerUpper(token string) bool {
	_, size := utf8.DecodeRuneInString(token)
	return strings.IndexFunc(token[size:], unicode.IsUpper) >= 0
}

// opensSentence reports whether a word after before starts a sentence, a line or a list item,
// where any word is capitalised.
func opensSentence(before string) bool {
	before = strings.TrimRight(before, " \t*_\"'(“‘")
	if before == "" {
		return true
	}
	last, _ := utf8.DecodeLastRuneInString(before)
	return strings.ContainsRune(".!?:;\n#>|-•—…✓✅❌", last)
}

func hasOrdinaryEnding(rest string) bool {
	return strings.HasSuffix(rest, "ing") || strings.HasSuffix(rest, "ed") || strings.HasSuffix(rest, "ly")
}

// commonWords are English words, and the acronyms of this trade, that speech-to-text gets right
// without help. It need not be complete: a stray ordinary word costs one of 100 slots.
var commonWords = func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(commonWordList) {
		words[w] = true
	}
	return words
}()

const commonWordList = `
about above across act add added adds after again against ago all almost alone along already also
although always among and another answer any anyone anything anyway are area around ask asked asks
away back bad base based because become been before began begin behind being below best better
between big bit both box branch break brief bring broke broken bug bugs build builds built but button
call called calls came can cannot card case cases catch cause change changed changes chat check
checked checks choice choose chosen class clean clear click client close closed code come comes
comment commit commits common complete config confirm contains content context continue copy correct
cost could count cover create created creates current cut daily data date day days deal decide
decided default delete deploy design desktop detail details did diff different directory disabled
disk does done don dont door down draft drop due during each early easy edit either else empty
enabled end ends enough enter entire entry env error errors even event ever every everything exact
exactly example except exist exists expect expected explain fact fail failed fails failure fall
false far fast feature feel few field fields file files fill final finally find finds fine finish
finished first fit five fix fixed fixes flag flow folder follow following for force form found four
free friday from front full function gate gave get gets give given gives goes going gone good got
great green group had half hand handle happen happens hard has have having head hear heard held help
here hidden high hit hold holds home hook host hour hours how however human idea ignore important in
include included includes including info input inside instead into introduce issue issues item items
its itself job jobs join just keep keeps kept key keys kind knew know known label large last late
later latest lead leads learn least leave left length less let lets level light like limit line
lines link list listed lists little live load local lock log logs long longer look looks lose lost
lot love low machine made main make makes making manual many mark match matter may maybe mean means
meant meanwhile meet merge merged message messages met might mind mine minute minutes miss missing
mode model monday month more morning most mostly move moved moves much must name named names near
nearly need needed needs neither never new news next nice night nine nobody none nor not note noted
notes nothing notice now number off offer often okay old once one ones only onto open opened opens
option options order other others otherwise our ours out output outside over own owner page pages
pane part parts pass passed passes past path pending per perhaps person phone pick place plain plan
please plus point points port possible prefer press previous probably problem process production
project projects prompt proper proposed protected public pull push pushed put puts question questions
queue quick quickly quite ran rather read reading reads ready real really reason recent record red
release remain remove removed removes rename repeat replace reply report reported repo request
require required requires rest result results retry return returns review reviewed right risk room
root row rule rules run running runs safe said same saturday save saved say says screen search
second section see seem seems seen select send sends sent separate server service session set sets
setting settings setup seven several shall share she should show shown shows side sign simple since
single six size skip slow small so some someone something soon sorry sort source space speak special
specific split stack staging stand start started starts state status stay step steps still stop
stopped stops store stored story string such suggest summary sunday support sure switch system tab
table tag take taken takes talk target task tasks team tell ten term terms test tested testing tests
text than thank thanks that the their theirs them themselves then there therefore these they thing
things think third this those though thought three through thursday thus ticket time times title to
today together told tomorrow tonight too took tool top total touch track tree tried tries true try
tuesday turn turns two type under unless until update updated updates upon use used user users uses
using usual usually value verified verify very view wait waiting walk want wanted wants warning was
watch way ways web wednesday week well went were what whatever when whenever where whether which
while white who whole whom whose why wide will wish with within without won word words work worked
working works worktree would write writes written wrong wrote yes yesterday yet you your yours zero

api cli cpu css csv dns gpu html http https id ide ios json jwt llm mcp ok okay os pdf pr prs ram
rest sdk sql ssh tls todo tui ui url urls usb utc uuid ux vm vpn xml yaml
january february march april june july august september october november december
`
