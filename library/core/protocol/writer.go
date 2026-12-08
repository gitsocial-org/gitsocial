// writer.go - GitMsg protocol message formatting and header generation
package protocol

import (
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
)

// OriginFields are the header fields that carry the origin of an imported message.
var OriginFields = []string{"origin-author-email", "origin-author-name", "origin-platform", "origin-time", "origin-url"}

// CreateHeader formats a Header struct into a GitMsg trailer line.
func CreateHeader(header Header) string {
	fields := make([]string, 0, len(header.Fields)+4)
	fields = append(fields, fmt.Sprintf(`ext="%s"`, header.Ext))
	if ev, ok := header.Fields["ext-v"]; ok {
		fields = append(fields, fmt.Sprintf(`ext-v="%s"`, ev))
	}

	// Field order per GITMSG.md: ext, ext-v, type, edits, accepts, adopts, retracted, origin, extension-specific, v
	if t, ok := header.Fields["type"]; ok {
		fields = append(fields, fmt.Sprintf(`type="%s"`, t))
	}
	if e, ok := header.Fields["edits"]; ok {
		fields = append(fields, fmt.Sprintf(`edits="%s"`, e))
	}
	if a, ok := header.Fields["accepts"]; ok {
		fields = append(fields, fmt.Sprintf(`accepts="%s"`, a))
	}
	if a, ok := header.Fields["adopts"]; ok {
		fields = append(fields, fmt.Sprintf(`adopts="%s"`, a))
	}
	if r, ok := header.Fields["retracted"]; ok && r == "true" {
		fields = append(fields, `retracted="true"`)
	}

	// Origin fields (core, ordered alphabetically within group)
	for _, originKey := range OriginFields {
		if v, ok := header.Fields[originKey]; ok {
			fields = append(fields, fmt.Sprintf(`%s="%s"`, originKey, v))
		}
	}

	// Extension-declared priority fields (before alphabetical remainder)
	placed := map[string]bool{"type": true, "edits": true, "accepts": true, "adopts": true, "retracted": true, "ext-v": true}
	for _, k := range header.FieldOrder {
		if v, ok := header.Fields[k]; ok {
			fields = append(fields, fmt.Sprintf(`%s="%s"`, k, v))
			placed[k] = true
		}
	}
	for k := range header.Fields {
		if strings.HasPrefix(k, "origin-") {
			placed[k] = true
		}
	}
	// Remaining fields alphabetically
	keys := make([]string, 0, len(header.Fields))
	for k := range header.Fields {
		if !placed[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		fields = append(fields, fmt.Sprintf(`%s="%s"`, k, header.Fields[k]))
	}

	fields = append(fields, fmt.Sprintf(`v="%s"`, header.V))

	return fmt.Sprintf("GitMsg: %s", strings.Join(fields, "; "))
}

// CreateRefSection formats a Ref struct into a GitMsg-Ref trailer with continuation lines.
func CreateRefSection(ref Ref) string {
	fields := make([]string, 0, len(ref.Fields)+6)
	fields = append(fields, fmt.Sprintf(`ext="%s"`, ref.Ext))

	if t, ok := ref.Fields["type"]; ok {
		fields = append(fields, fmt.Sprintf(`type="%s"`, SafeValue(t)))
	}

	fields = append(fields, fmt.Sprintf(`author="%s"`, SafeValue(ref.Author)))
	fields = append(fields, fmt.Sprintf(`email="%s"`, SafeValue(ref.Email)))
	fields = append(fields, fmt.Sprintf(`time="%s"`, ref.Time))

	// Extension-declared priority fields (before alphabetical remainder)
	placed := map[string]bool{"type": true}
	for _, k := range ref.FieldOrder {
		if v, ok := ref.Fields[k]; ok {
			fields = append(fields, fmt.Sprintf(`%s="%s"`, k, SafeValue(v)))
			placed[k] = true
		}
	}
	// Remaining fields alphabetically
	keys := make([]string, 0, len(ref.Fields))
	for k := range ref.Fields {
		if !placed[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		fields = append(fields, fmt.Sprintf(`%s="%s"`, k, SafeValue(ref.Fields[k])))
	}

	fields = append(fields, fmt.Sprintf(`ref="%s"`, ref.Ref))
	fields = append(fields, fmt.Sprintf(`v="%s"`, ref.V))

	headerLine := fmt.Sprintf("GitMsg-Ref: %s", strings.Join(fields, "; "))

	if ref.Metadata != "" {
		// Prefix each line with space for trailer continuation
		metaLines := strings.Split(ref.Metadata, "\n")
		for i, line := range metaLines {
			metaLines[i] = " " + line
		}
		return headerLine + "\n" + strings.Join(metaLines, "\n")
	}

	return headerLine
}

// QuoteContent prefixes each line with "> " for blockquote formatting in GitMsg-Ref metadata.
func QuoteContent(content string) string {
	if content == "" {
		return ""
	}
	content = strings.TrimSuffix(content, "\n")
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}
	return strings.Join(lines, "\n")
}

// UnquoteContent reverses QuoteContent: extracts blockquoted content from GitMsg-Ref
// metadata by keeping only lines starting with ">" and stripping the marker.
// Lines that don't start with ">" are ignored (they aren't part of the quoted content).
func UnquoteContent(metadata string) string {
	if metadata == "" {
		return ""
	}
	var out []string
	for _, line := range strings.Split(metadata, "\n") {
		if !strings.HasPrefix(line, ">") {
			continue
		}
		stripped := strings.TrimPrefix(line, ">")
		stripped = strings.TrimPrefix(stripped, " ")
		out = append(out, stripped)
	}
	return strings.Join(out, "\n")
}

// FormatMessage assembles content, header, and refs into a commit message; it refuses a value or a text line that a reader cannot parse, with its name.
func FormatMessage(content string, header Header, references []Ref) (string, error) {
	if err := CheckText(content); err != nil {
		return "", err
	}
	if err := checkFieldValues(header.Fields, map[string]string{"ext": header.Ext, "v": header.V}); err != nil {
		return "", err
	}
	parts := make([]string, 0, 2+len(references)+1)
	parts = append(parts, strings.TrimSpace(content))
	parts = append(parts, "") // blank line separating body from trailer block
	parts = append(parts, CreateHeader(header))

	for _, ref := range references {
		if err := checkFieldValues(map[string]string{"ext": ref.Ext, "ref": ref.Ref, "time": ref.Time, "v": ref.V}); err != nil {
			return "", err
		}
		parts = append(parts, CreateRefSection(ref))
	}

	return strings.Join(parts, "\n"), nil
}

// RefTime returns the time field of a reference section: the instant in UTC, as RFC 3339.
func RefTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// RetractionMessage returns the message with no text that retracts the item that editsRef names, with the other header fields and their order.
func RetractionMessage(ext, editsRef string, fields map[string]string, fieldOrder []string) (string, error) {
	all := map[string]string{}
	maps.Copy(all, fields)
	all["edits"], all["retracted"] = editsRef, "true"
	return FormatMessage("", Header{Ext: ext, V: "0.1.0", Fields: all, FieldOrder: fieldOrder}, nil)
}

// checkFieldValues returns an error that names the first field, by name, whose value has a quote or a line break.
func checkFieldValues(sets ...map[string]string) error {
	var names []string
	values := map[string]string{}
	for _, set := range sets {
		for name, value := range set {
			names = append(names, name)
			values[name] = value
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if strings.ContainsAny(values[name], "\"\n\r") {
			return fmt.Errorf("field %s has a quote or a line break: remove it", name)
		}
	}
	return nil
}

// CheckText returns an error that names the first line of the text, with no outer spaces, that a reader takes as the header.
func CheckText(content string) error {
	for i, line := range strings.Split(strings.TrimSpace(content), "\n") {
		if strings.HasPrefix(line, "GitMsg: ") {
			return fmt.Errorf("line %d of the text starts with \"GitMsg: \", which a reader takes as the header: change it", i+1)
		}
	}
	return nil
}

// SafeValue returns a value that a writer derives from a commit or a forge, with each quote as ' and each line break as a space.
func SafeValue(value string) string {
	return strings.NewReplacer(`"`, "'", "\r\n", " ", "\n", " ", "\r", " ").Replace(value)
}
