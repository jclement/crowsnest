// Which files a publish takes (DESIGN.md 24.1).
//
// A folder goes whole: its index.md, index.html or README.md is the page, and every regular file
// under it (no hidden ones, no links) goes with it. A single file goes with what it refers to by a
// relative path at or below its own folder: images and links in Markdown, src/href/poster/srcset
// in HTML, url() and @import in CSS, the last two followed through the HTML and CSS files they
// name. What a script loads is not something text can show, so `include` names those files.
//
// Finding references is deliberately loose (patterns, not parsers): a false match names a file
// that does not exist, or one beside the page that the agent could have published anyway. What
// may be read is decided by attach's confinement and the rules in relative, not by the patterns.

package pages

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jclement/crowsnest/internal/attach"
)

// collection is what a publish stores: the entry first, then its files, and what was left out.
type collection struct {
	name    string // the page's default name
	files   []loaded
	skipped []string
}

// collector reads files for one publish, holding it to the limits.
type collector struct {
	dir   string
	roots []string
	total int64
	seen  map[string]bool
	out   collection
}

func collect(input Input, roots []string) (collection, error) {
	target := filepath.Clean(input.Path)
	if input.Path == "" || !filepath.IsAbs(input.Path) {
		return collection{}, refuse("Name the file or folder to publish.")
	}
	if len(roots) == 0 {
		return collection{}, refuse("crowsnest does not know a directory you may publish from.")
	}
	if kinds[strings.ToLower(filepath.Ext(target))] == "" {
		return collectFolder(input, target, roots)
	}
	c := &collector{dir: filepath.Dir(target), roots: roots, seen: map[string]bool{}}
	entry := filepath.Base(target)
	c.out.name = defaultName(target)
	if err := c.add(entry, MaxEntryBytes); err != nil {
		return collection{}, err
	}
	if err := c.addIncludes(input.Include); err != nil {
		return collection{}, err
	}
	if err := c.follow(); err != nil {
		return collection{}, err
	}
	return c.out, nil
}

// collectFolder takes a whole folder.
func collectFolder(input Input, dir string, roots []string) (collection, error) {
	names, err := attach.ListConfined(dir, roots, MaxFiles+1)
	if err != nil {
		return collection{}, refuse("%s cannot be published: %v. Publish a .md, .html, .diff or .patch file, or a folder (not your whole working directory) inside your working or job directory.", input.Path, err)
	}
	if len(names) > MaxFiles {
		return collection{}, refuse("%s holds more than %d files, the most a page may have. Publish the page file alone (its images come along), or a smaller folder.", input.Path, MaxFiles)
	}
	sort.Strings(names)
	entry := ""
	for _, candidate := range entryNames {
		if i := sort.SearchStrings(names, candidate); i < len(names) && names[i] == candidate {
			entry = candidate
			break
		}
	}
	if entry == "" {
		return collection{}, refuse("%s has no %s. Name the page file itself, or add one.", input.Path, strings.Join(entryNames, ", "))
	}
	c := &collector{dir: dir, roots: roots, seen: map[string]bool{}}
	c.out.name = filepath.Base(dir)
	if err := c.add(entry, MaxEntryBytes); err != nil {
		return collection{}, err
	}
	for _, name := range names {
		if err := c.add(name, MaxFileBytes); err != nil {
			return collection{}, err
		}
	}
	return c.out, c.addIncludes(input.Include)
}

// defaultName is a page file's name. index.* and README.* say nothing, so theirs has the folder.
func defaultName(target string) string {
	base := filepath.Base(target)
	stem := strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	if stem == "index" || stem == "readme" {
		return filepath.Base(filepath.Dir(target)) + "/" + base
	}
	return base
}

// addIncludes adds the files the agent named itself: unlike a reference, a missing one is refused.
func (c *collector) addIncludes(names []string) error {
	for _, name := range names {
		rel, ok := relative("", filepath.ToSlash(name))
		if !ok {
			return refuse("%s cannot be included: name a file at or below the page's folder, by a relative path with no hidden part.", name)
		}
		if err := c.add(rel, MaxFileBytes); err != nil {
			return err
		}
	}
	return nil
}

// follow adds what the collected files refer to, and what those refer to. A reference that cannot
// be read is left out and said so; one that breaks a limit refuses the publish.
func (c *collector) follow() error {
	skipped := map[string]bool{}
	for i := 0; i < len(c.out.files); i++ { // add appends while this walks
		file := c.out.files[i]
		for _, reference := range references(file) {
			rel, ok := relative(path.Dir(file.path), reference)
			if !ok {
				if leavesFolder(reference) && !skipped[reference] {
					skipped[reference] = true
					c.out.skipped = append(c.out.skipped, reference+": outside the page's folder")
				}
				continue
			}
			err := c.add(rel, MaxFileBytes)
			var missing *missingError
			switch {
			case errors.As(err, &missing):
				if !skipped[rel] {
					skipped[rel] = true
					c.out.skipped = append(c.out.skipped, rel+": "+missing.reason)
				}
			case err != nil:
				return err
			}
		}
	}
	return nil
}

// missingError is a file that could not be read (missing, a directory, outside the directories).
type missingError struct{ name, reason string }

func (e *missingError) Error() string { return e.name + ": " + e.reason }

// add reads one file (by its path relative to the page's folder) into the collection.
func (c *collector) add(rel string, limit int64) error {
	if c.seen[rel] {
		return nil
	}
	if len(c.out.files) >= MaxFiles {
		return refuse("The page has more than %d files, the most one may have.", MaxFiles)
	}
	file, size, err := attach.OpenConfined(filepath.Join(c.dir, filepath.FromSlash(rel)), c.roots, limit)
	var tooLarge *attach.TooLargeError
	switch {
	case errors.As(err, &tooLarge):
		return refuse("%s is larger than %s, the most it may be.", rel, attach.FormatSize(limit))
	case err != nil && len(c.out.files) == 0:
		return refuse("%s could not be read: %v. A page must be inside your working or job directory.", rel, err)
	case err != nil:
		return &missingError{name: rel, reason: reasonOf(err)}
	}
	defer func() { _ = file.Close() }()
	if c.total+size > MaxVersionBytes {
		return refuse("The page and its files are larger than %s together, the most a page may be.", attach.FormatSize(MaxVersionBytes))
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1)) // it may have grown since the check
	if err != nil {
		return fmt.Errorf("reading %s: %w", rel, err)
	}
	if int64(len(data)) > limit || c.total+int64(len(data)) > MaxVersionBytes {
		return refuse("%s grew past the limit while it was being read; try again.", rel)
	}
	if len(c.out.files) == 0 && (len(data) == 0 || !utf8.Valid(data)) {
		return refuse("%s must be text in UTF-8, and not empty.", rel)
	}
	c.seen[rel] = true
	c.total += int64(len(data))
	c.out.files = append(c.out.files, loaded{path: rel, data: data})
	return nil
}

func reasonOf(err error) string {
	if errors.Is(err, attach.ErrOutside) {
		return "outside your directories"
	}
	text := err.Error()
	if i := strings.LastIndex(text, ": "); i >= 0 {
		return text[i+2:]
	}
	return "not a regular file"
}

// ---- References --------------------------------------------------------------------------

var (
	mdLink    = regexp.MustCompile(`\]\(\s*(?:<([^>\n]+)>|([^)\s]+))`)
	mdDef     = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:\s*(?:<([^>\n]+)>|(\S+))`)
	htmlAttr  = regexp.MustCompile(`(?i)\b(?:src|href|poster|data-src)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	htmlSet   = regexp.MustCompile(`(?i)\bsrcset\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	cssURL    = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)\s"']+))\s*\)`)
	cssImport = regexp.MustCompile(`(?i)@import\s+(?:"([^"]*)"|'([^']*)')`)
	jsImport  = regexp.MustCompile(`\b(?:from|import)\s*\(?\s*(?:"(\.[^"\n]*)"|'(\.[^'\n]*)')`)
)

// references are the URLs a file refers to, as written. Only text that can refer is read.
func references(file loaded) []string {
	var patterns []*regexp.Regexp
	switch strings.ToLower(path.Ext(file.path)) {
	case ".md", ".markdown":
		patterns = []*regexp.Regexp{mdLink, mdDef}
	case ".html", ".htm":
		patterns = []*regexp.Regexp{htmlAttr, cssURL, cssImport, jsImport}
	case ".css":
		patterns = []*regexp.Regexp{cssURL, cssImport}
	case ".js", ".mjs":
		patterns = []*regexp.Regexp{jsImport}
	default:
		return nil
	}
	text := string(file.data)
	var found []string
	for _, pattern := range patterns {
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			found = append(found, strings.Join(match[1:], "")) // one group matched
		}
	}
	if strings.HasPrefix(strings.ToLower(path.Ext(file.path)), ".htm") {
		for _, match := range htmlSet.FindAllStringSubmatch(text, -1) {
			for _, candidate := range strings.Split(match[1]+match[2], ",") {
				if fields := strings.Fields(candidate); len(fields) > 0 {
					found = append(found, fields[0])
				}
			}
		}
	}
	return found
}

// relative resolves a reference in a file in folder from (both relative to the page's folder) to
// a path in the page. It accepts only a relative path that stays at or below the page's folder
// and has no hidden part (a page that mentions .env does not publish it).
func relative(from, reference string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(reference))
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.Path == "" ||
		strings.HasPrefix(parsed.Path, "/") || strings.ContainsAny(parsed.Path, "\\\x00") {
		return "", false
	}
	rel := path.Join(from, parsed.Path)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return "", false
		}
	}
	return rel, true
}

// leavesFolder reports a relative reference that was refused for climbing out, which the agent
// should hear about; a web address or an anchor is not a missing file.
func leavesFolder(reference string) bool {
	parsed, err := url.Parse(strings.TrimSpace(reference))
	return err == nil && parsed.Scheme == "" && parsed.Host == "" && strings.HasPrefix(path.Clean(parsed.Path), "../")
}

// ---- Types -------------------------------------------------------------------------------

// types is what each file is served as, by extension; anything else is a download. It decides
// only how a page's own files load inside the page: the HTTP layer keeps every one of them out of
// the app's origin (a sandboxing policy on each, whatever its type).
var types = map[string]string{
	".html": "text/html", ".htm": "text/html", ".css": "text/css", ".js": "text/javascript", ".mjs": "text/javascript",
	".json": "application/json", ".csv": "text/csv", ".txt": "text/plain", ".md": "text/plain", ".markdown": "text/plain",
	".diff": "text/plain", ".patch": "text/plain",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".svg": "image/svg+xml", ".ico": "image/x-icon",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".wav": "audio/wav", ".pdf": "application/pdf",
}

func typeOf(name string) string {
	if known := types[strings.ToLower(path.Ext(name))]; known != "" {
		return known
	}
	return "application/octet-stream"
}
