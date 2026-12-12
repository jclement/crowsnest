package link

import (
	"bytes"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func ValidCopy(data []byte) bool {
	return len(data) <= MaxCopy && utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}
func ValidFile(name string, size int64) bool {
	if size < 0 || size > MaxFile || len(name) > 240 || !utf8.ValidString(name) || !filepath.IsLocal(name) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || strings.TrimSpace(name) != name || strings.ContainsAny(name, "/\\:*?\"<>|") {
		return false
	}
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
