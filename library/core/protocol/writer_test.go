// writer_test.go - Tests for GitMsg protocol message formatting
package protocol

import (
	"strings"
	"testing"
)

func TestCreateHeader(t *testing.T) {
	tests := []struct {
		name   string
		header Header
		check  func(t *testing.T, result string)
	}{
		{
			name: "basic post",
			header: Header{
				Ext: "social",
				V:   "0.1.0",
				Fields: map[string]string{
					"type": "post",
				},
			},
			check: func(t *testing.T, result string) {
				if !strings.HasPrefix(result, "GitMsg: ") {
					t.Errorf("missing prefix: %q", result)
				}
				if !strings.Contains(result, `ext="social"`) {
					t.Error("missing ext")
				}
				if !strings.Contains(result, `type="post"`) {
					t.Error("missing type")
				}
				if !strings.Contains(result, `v="0.1.0"`) {
					t.Error("missing v")
				}
			},
		},
		{
			name: "field ordering: ext first, v last",
			header: Header{
				Ext: "social",
				V:   "0.1.0",
				Fields: map[string]string{
					"type": "post",
				},
			},
			check: func(t *testing.T, result string) {
				extIdx := strings.Index(result, `ext="social"`)
				typeIdx := strings.Index(result, `type="post"`)
				vIdx := strings.Index(result, `v="0.1.0"`)
				if extIdx > typeIdx || typeIdx > vIdx {
					t.Errorf("wrong field order: ext=%d, type=%d, v=%d in %q", extIdx, typeIdx, vIdx, result)
				}
			},
		},
		{
			name: "edits before extension fields",
			header: Header{
				Ext: "social",
				V:   "0.1.0",
				Fields: map[string]string{
					"type":  "post",
					"edits": "#commit:abc123456789@main",
				},
			},
			check: func(t *testing.T, result string) {
				editsIdx := strings.Index(result, `edits=`)
				vIdx := strings.Index(result, `v="0.1.0"`)
				if editsIdx > vIdx {
					t.Errorf("edits should come before v in %q", result)
				}
			},
		},
		{
			name: "retracted field",
			header: Header{
				Ext: "social",
				V:   "0.1.0",
				Fields: map[string]string{
					"type":      "post",
					"retracted": "true",
				},
			},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, `retracted="true"`) {
					t.Errorf("missing retracted in %q", result)
				}
			},
		},
		{
			name: "social-specific reply-to and original",
			header: Header{
				Ext: "social",
				V:   "0.1.0",
				Fields: map[string]string{
					"type":     "comment",
					"reply-to": "#commit:abc123456789@main",
					"original": "#commit:def456789abc@main",
				},
			},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, `reply-to="#commit:abc123456789@main"`) {
					t.Errorf("missing reply-to in %q", result)
				}
				if !strings.Contains(result, `original="#commit:def456789abc@main"`) {
					t.Errorf("missing original in %q", result)
				}
			},
		},
		{
			name: "non-social extension ignores reply-to/original ordering",
			header: Header{
				Ext: "pm",
				V:   "0.1.0",
				Fields: map[string]string{
					"type":  "issue",
					"state": "open",
				},
			},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, `ext="pm"`) {
					t.Error("missing ext")
				}
				if !strings.Contains(result, `state="open"`) {
					t.Error("missing state")
				}
			},
		},
		{
			name: "no extension fields",
			header: Header{
				Ext:    "social",
				V:      "0.1.0",
				Fields: map[string]string{},
			},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, `ext="social"`) || !strings.Contains(result, `v="0.1.0"`) {
					t.Errorf("missing required fields in %q", result)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CreateHeader(tt.header)
			tt.check(t, result)
		})
	}
}

func TestCreateRefSection(t *testing.T) {
	tests := []struct {
		name  string
		ref   Ref
		check func(t *testing.T, result string)
	}{
		{
			name: "basic ref",
			ref: Ref{
				Ext:    "social",
				Author: "Alice",
				Email:  "alice@example.com",
				Time:   "2025-10-21T12:00:00Z",
				Ref:    "#commit:abc123456789",
				V:      "0.1.0",
				Fields: map[string]string{},
			},
			check: func(t *testing.T, result string) {
				if !strings.HasPrefix(result, "GitMsg-Ref: ") {
					t.Error("missing prefix")
				}
				if !strings.Contains(result, `author="Alice"`) {
					t.Error("missing author")
				}
				if !strings.Contains(result, `email="alice@example.com"`) {
					t.Error("missing email")
				}
				if !strings.Contains(result, `ref="#commit:abc123456789"`) {
					t.Error("missing ref")
				}
			},
		},
		{
			name: "ref with metadata",
			ref: Ref{
				Ext:      "social",
				Author:   "Bob",
				Email:    "bob@example.com",
				Time:     "2025-10-21T12:00:00Z",
				Ref:      "#commit:abc123456789",
				V:        "0.1.0",
				Fields:   map[string]string{},
				Metadata: "> Quoted content\n> Second line",
			},
			check: func(t *testing.T, result string) {
				lines := strings.Split(result, "\n")
				if len(lines) < 3 {
					t.Fatalf("expected at least 3 lines, got %d", len(lines))
				}
				if lines[1] != " > Quoted content" {
					t.Errorf("line 1 = %q, want %q", lines[1], " > Quoted content")
				}
				if lines[2] != " > Second line" {
					t.Errorf("line 2 = %q, want %q", lines[2], " > Second line")
				}
			},
		},
		{
			name: "ref with extension fields",
			ref: Ref{
				Ext:    "social",
				Author: "Charlie",
				Email:  "c@example.com",
				Time:   "2025-10-21T12:00:00Z",
				Ref:    "#commit:abc123456789",
				V:      "0.1.0",
				Fields: map[string]string{"type": "comment"},
			},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, `type="comment"`) {
					t.Errorf("missing type field in %q", result)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CreateRefSection(tt.ref)
			tt.check(t, result)
		})
	}
}

func TestQuoteContent(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "single line",
			input: "Hello world",
			want:  "> Hello world",
		},
		{
			name:  "multiple lines",
			input: "Line 1\nLine 2\nLine 3",
			want:  "> Line 1\n> Line 2\n> Line 3",
		},
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
		{
			name:  "trailing newline stripped",
			input: "Content\n",
			want:  "> Content",
		},
		{
			name:  "empty lines quoted",
			input: "Before\n\nAfter",
			want:  "> Before\n> \n> After",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := QuoteContent(tt.input)
			if got != tt.want {
				t.Errorf("QuoteContent(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestUnquoteContent(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"single line", "> hello", "hello"},
		{"multi-line", "> first\n> second\n> third", "first\nsecond\nthird"},
		{"blank line marker", "> first\n>\n> third", "first\n\nthird"},
		{"no leading space after marker", ">hello", "hello"},
		{"non-quoted lines dropped", "> kept\nnot quoted\n> also kept", "kept\nalso kept"},
		{"roundtrip with QuoteContent", QuoteContent("line one\nline two"), "line one\nline two"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := UnquoteContent(tt.in)
			if got != tt.want {
				t.Errorf("UnquoteContent(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestFormatMessage(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		header     Header
		references []Ref
		check      func(t *testing.T, result string)
	}{
		{
			name:    "content and header",
			content: "Hello world!",
			header:  Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "post"}},
			check: func(t *testing.T, result string) {
				if !strings.HasPrefix(result, "Hello world!") {
					t.Error("should start with content")
				}
				if !strings.Contains(result, "GitMsg:") {
					t.Error("missing header")
				}
			},
		},
		{
			name:    "content, header, and refs",
			content: "A comment",
			header:  Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "comment"}},
			references: []Ref{
				{
					Ext:    "social",
					Author: "Alice",
					Email:  "alice@example.com",
					Time:   "2025-10-21T12:00:00Z",
					Ref:    "#commit:abc123456789",
					V:      "0.1.0",
					Fields: map[string]string{},
				},
			},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, "GitMsg-Ref:") {
					t.Error("missing ref section")
				}
			},
		},
		{
			name:    "empty content",
			content: "",
			header:  Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "post"}},
			check: func(t *testing.T, result string) {
				if !strings.Contains(result, "GitMsg:") {
					t.Error("missing header")
				}
			},
		},
		{
			name:    "content is trimmed",
			content: "  spaces  ",
			header:  Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "post"}},
			check: func(t *testing.T, result string) {
				if !strings.HasPrefix(result, "spaces") {
					t.Errorf("content not trimmed: %q", result)
				}
			},
		},
		{
			name:    "no blank lines between trailers",
			content: "A comment",
			header:  Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "comment"}},
			references: []Ref{
				{
					Ext: "social", Author: "Alice", Email: "a@b.com",
					Time: "2025-01-01T00:00:00Z", Ref: "#commit:abc123456789",
					V: "0.1.0", Fields: map[string]string{},
				},
				{
					Ext: "social", Author: "Bob", Email: "b@b.com",
					Time: "2025-01-02T00:00:00Z", Ref: "#commit:def456789abc",
					V: "0.1.0", Fields: map[string]string{},
				},
			},
			check: func(t *testing.T, result string) {
				lines := strings.Split(result, "\n")
				// Find the GitMsg: line
				for i, line := range lines {
					if strings.HasPrefix(line, "GitMsg: ") {
						// Next line should be GitMsg-Ref, not blank
						if i+1 < len(lines) && lines[i+1] == "" {
							t.Error("blank line between GitMsg and GitMsg-Ref")
						}
					}
					if strings.HasPrefix(line, "GitMsg-Ref: ") {
						// Check next non-continuation line isn't blank
						j := i + 1
						for j < len(lines) && strings.HasPrefix(lines[j], " ") {
							j++
						}
						if j < len(lines) && lines[j] == "" {
							t.Error("blank line between GitMsg-Ref trailers")
						}
					}
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := FormatMessage(tt.content, tt.header, tt.references)
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, result)
		})
	}
}

// TestFormatMessage_roundTrip holds each field kind of a header and a reference section to the value that ParseMessage gives back.
func TestFormatMessage_roundTrip(t *testing.T) {
	header := Header{Ext: "pm", V: "0.1.0", FieldOrder: []string{"state"}, Fields: map[string]string{
		"ext-v": "1.0", "type": "issue", "edits": "#commit:abc123456789@gitmsg/pm", "accepts": "https://example.com/f#commit:abc123456780", "adopts": "#commit:abc123456781",
		"state": "open", "labels": "kind/bug,area/x y", "assignees": "a@example.com", "due": "2026-01-02",
	}}
	ApplyOrigin(header.Fields, &Origin{AuthorName: `Ann "A"` + "\nLee", AuthorEmail: `a"@example.com`, Platform: "github", Time: "2025-10-21T12:00:00Z", URL: "https://example.com/i/1"})
	refs := []Ref{{Ext: "social", Author: `Bob "B" Roe`, Email: "b\r\n@example.com", Time: "2025-10-21T12:00:00Z", Ref: "#commit:abc123456782", V: "0.1.0", Fields: map[string]string{"type": "post", "state": `x"y`}, Metadata: "> said \"hi\""}}
	formatted, err := FormatMessage("Subject\n\nBody with \"quotes\"", header, refs)
	if err != nil {
		t.Fatalf("FormatMessage() error = %v", err)
	}
	parsed := ParseMessage(formatted)
	if parsed == nil {
		t.Fatal("ParseMessage() = nil")
	}
	want := map[string]string{}
	for k, v := range header.Fields {
		want[k] = v
	}
	want["origin-author-name"], want["origin-author-email"] = "Ann 'A' Lee", "a'@example.com"
	if parsed.Header.Ext != "pm" || parsed.Header.V != "0.1.0" || len(parsed.Header.Fields) != len(want) {
		t.Fatalf("header = %+v, want %v", parsed.Header, want)
	}
	for k, v := range want {
		if parsed.Header.Fields[k] != v {
			t.Errorf("field %s = %q, want %q", k, parsed.Header.Fields[k], v)
		}
	}
	if parsed.Content != "Subject\n\nBody with \"quotes\"" {
		t.Errorf("content = %q", parsed.Content)
	}
	if len(parsed.References) != 1 {
		t.Fatalf("references = %d, want 1", len(parsed.References))
	}
	ref := parsed.References[0]
	if ref.Ext != "social" || ref.Author != "Bob 'B' Roe" || ref.Email != "b @example.com" || ref.Time != "2025-10-21T12:00:00Z" || ref.Ref != "#commit:abc123456782" || ref.V != "0.1.0" || ref.Fields["type"] != "post" || ref.Fields["state"] != "x'y" || ref.Metadata != "> said \"hi\"" {
		t.Errorf("reference = %+v", ref)
	}
	for _, tc := range []struct {
		name   string
		header Header
		refs   []Ref
	}{
		{"labels", Header{Ext: "pm", V: "0.1.0", Fields: map[string]string{"labels": `a"b,kind/x`}}, nil},
		{"title", Header{Ext: "pm", V: "0.1.0", Fields: map[string]string{"title": "a\nb"}}, nil},
		{"tag", Header{Ext: "release", V: "0.1.0", Fields: map[string]string{"tag": "a\rb"}}, nil},
		{"ext", Header{Ext: `p"m`, V: "0.1.0"}, nil},
		{"v", Header{Ext: "pm", V: "0\n1"}, nil},
		{"ref", Header{Ext: "pm", V: "0.1.0"}, []Ref{{Ext: "pm", Author: "A", Email: "a@example.com", Time: "t", Ref: `#commit:"x`, V: "0.1.0"}}},
		{"time", Header{Ext: "pm", V: "0.1.0"}, []Ref{{Ext: "pm", Author: "A", Email: "a@example.com", Time: "2025-10-21\n12:00:00Z", Ref: "#commit:abc123456789", V: "0.1.0"}}},
		{"ext", Header{Ext: "pm", V: "0.1.0"}, []Ref{{Ext: `s"ocial`, Author: "A", Email: "a@example.com", Time: "t", Ref: "#commit:abc123456789", V: "0.1.0"}}},
	} {
		if _, err := FormatMessage("x", tc.header, tc.refs); err == nil || !strings.Contains(err.Error(), "field "+tc.name+" ") {
			t.Errorf("FormatMessage() with a quote in %s: error = %v, want one that names the field", tc.name, err)
		}
	}
	for _, content := range []string{"GitMsg: x", "  GitMsg: x\n\nBody", "Subject\n\nGitMsg: ext=\"social\"; v=\"0.1.0\"", "Subject\r\nGitMsg: x"} {
		if _, err := FormatMessage(content, Header{Ext: "pm", V: "0.1.0"}, nil); err == nil || !strings.Contains(err.Error(), `starts with "GitMsg: "`) {
			t.Errorf("FormatMessage(%q) error = %v, want one that names the line", content, err)
		}
	}
	for _, content := range []string{"Subject\n\n  GitMsg: x", "Subject\n\ngitmsg: x", "Subject\n\nGitMsg:x", "Subject\n\nGitMsg-Ref: ext=\"social\"; author=\"A\"; email=\"a@example.com\"; time=\"t\"; ref=\"#commit:abc123456789\"; v=\"0.1.0\""} {
		formatted, err := FormatMessage(content, Header{Ext: "pm", V: "0.1.0"}, nil)
		if err != nil {
			t.Fatalf("FormatMessage(%q) error = %v", content, err)
		}
		if parsed := ParseMessage(formatted); parsed == nil || parsed.Content != content || parsed.Header.Ext != "pm" || len(parsed.References) != 0 {
			t.Errorf("ParseMessage() of the text %q = %+v, want the text back", content, parsed)
		}
	}
}

// TestCreateRefSection_authorWithAQuote holds the author, the email and the copied fields of a reference section to the safe form.
func TestCreateRefSection_authorWithAQuote(t *testing.T) {
	section := CreateRefSection(Ref{Ext: "social", Author: `Ann "A" Lee`, Email: "a\"@example.com", Time: "2025-10-21T12:00:00Z", Ref: "#commit:abc123456789", V: "0.1.0", FieldOrder: []string{"due"}, Fields: map[string]string{"type": "po\"st", "due": "d\"1", "state": "x\"y"}})
	ref := ParseRefSection(section)
	if ref == nil || ref.Author != "Ann 'A' Lee" || ref.Email != "a'@example.com" || ref.Fields["type"] != "po'st" || ref.Fields["due"] != "d'1" || ref.Fields["state"] != "x'y" {
		t.Fatalf("ParseRefSection() = %+v, want the safe form", ref)
	}
}

// TestApplyOrigin_authorWithAQuote holds the origin fields to the safe form.
func TestApplyOrigin_authorWithAQuote(t *testing.T) {
	fields := map[string]string{"type": "post"}
	ApplyOrigin(fields, &Origin{AuthorName: "Ann \"A\"\nLee", AuthorEmail: `a"@example.com`})
	if fields["origin-author-name"] != "Ann 'A' Lee" || fields["origin-author-email"] != "a'@example.com" {
		t.Fatalf("ApplyOrigin() = %v, want the safe form", fields)
	}
}

func TestCreateRefSection_withMetadata(t *testing.T) {
	ref := Ref{
		Ext:      "social",
		Author:   "Alice",
		Email:    "alice@example.com",
		Time:     "2025-10-21T12:00:00Z",
		Ref:      "#commit:abc123456789",
		V:        "0.1.0",
		Fields:   map[string]string{"type": "quote"},
		Metadata: "> Some quoted content",
	}
	result := CreateRefSection(ref)
	if !strings.HasPrefix(result, "GitMsg-Ref: ") {
		t.Error("missing prefix")
	}
	if !strings.Contains(result, " > Some quoted content") {
		t.Error("metadata not included")
	}
	lines := strings.Split(result, "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 lines, got %d", len(lines))
	}
}

func TestCreateRefSection_socialFieldOrdering(t *testing.T) {
	ref := Ref{
		Ext:    "social",
		Author: "Bob",
		Email:  "bob@example.com",
		Time:   "2025-10-21T12:00:00Z",
		Ref:    "#commit:abc123456789",
		V:      "0.1.0",
		Fields: map[string]string{
			"type":     "comment",
			"reply-to": "#commit:def456789abc@main",
			"original": "#commit:ghi789abc123@main",
		},
	}
	result := CreateRefSection(ref)
	if !strings.Contains(result, `reply-to=`) {
		t.Error("missing reply-to")
	}
	if !strings.Contains(result, `original=`) {
		t.Error("missing original")
	}
	refIdx := strings.Index(result, `ref="#commit:abc123456789"`)
	vIdx := strings.Index(result, `v="0.1.0"`)
	replyIdx := strings.Index(result, `reply-to=`)
	if replyIdx > refIdx {
		t.Errorf("reply-to should come before ref: reply-to=%d, ref=%d", replyIdx, refIdx)
	}
	if refIdx > vIdx {
		t.Errorf("ref should come before v: ref=%d, v=%d", refIdx, vIdx)
	}
}

// TestCreateHeader_CoreFieldOrder pins the core fields ahead of every extension field in GITMSG 1.2 order.
func TestCreateHeader_CoreFieldOrder(t *testing.T) {
	got := CreateHeader(Header{Ext: "pm", V: "0.1.0", FieldOrder: []string{"state"}, Fields: map[string]string{
		"type": "issue", "edits": "#commit:aaaaaaaaaaaa@gitmsg/pm", "accepts": "https://f.example/r#commit:bbbbbbbbbbbb@gitmsg/pm",
		"adopts": "https://f.example/r#commit:cccccccccccc@gitmsg/pm", "retracted": "true", "origin-url": "https://x.example/1", "state": "open",
	}})
	want := `GitMsg: ext="pm"; type="issue"; edits="#commit:aaaaaaaaaaaa@gitmsg/pm"; accepts="https://f.example/r#commit:bbbbbbbbbbbb@gitmsg/pm"; adopts="https://f.example/r#commit:cccccccccccc@gitmsg/pm"; retracted="true"; origin-url="https://x.example/1"; state="open"; v="0.1.0"`
	if got != want {
		t.Errorf("header =\n%s\nwant\n%s", got, want)
	}
}
