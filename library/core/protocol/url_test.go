// url_test.go - Tests for URL normalization and host detection
package protocol

import (
	"strings"
	"testing"
)

func TestNormalizeURL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "https with .git suffix",
			input: "https://github.com/user/repo.git",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "ssh format",
			input: "git@github.com:user/repo.git",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "ssh without .git",
			input: "git@github.com:user/repo",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "mixed case hostname",
			input: "https://GitHub.com/User/Repo",
			want:  "https://github.com/User/Repo",
		},
		{
			name:  "no suffix to strip",
			input: "https://github.com/user/repo",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "trailing slash dropped",
			input: "https://github.com/user/repo/",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "repeated trailing slashes dropped",
			input: "https://github.com/user/repo//",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "repeated .git dropped",
			input: "https://github.com/user/repo.git.git",
			want:  "https://github.com/user/repo",
		},
		{
			name:  ".git before a trailing slash dropped",
			input: "https://github.com/user/repo.git/",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "already normalized",
			input: "https://github.com/user/repo",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
		{
			name:  "whitespace trimmed",
			input: "  https://github.com/user/repo  ",
			want:  "https://github.com/user/repo",
		},
		{
			name:  "gitlab url",
			input: "https://gitlab.com/user/repo.git",
			want:  "https://gitlab.com/user/repo",
		},
		{
			name:  "bitbucket url",
			input: "https://bitbucket.org/user/repo.git",
			want:  "https://bitbucket.org/user/repo",
		},
		{
			name:  "ssh gitlab format",
			input: "git@gitlab.com:org/project.git",
			want:  "https://gitlab.com/org/project",
		},
		{
			name:  "host-only url",
			input: "https://GITHUB.COM",
			want:  "https://github.com",
		},
		{
			name:  "s3 path edges trimmed",
			input: "s3://s3.example.com/bucket/repo/ #",
			want:  "s3://s3.example.com/bucket/repo",
		},
		{
			name:  "s3 path edges trimmed, unicode space",
			input: "s3://s3.example.com/bucket /",
			want:  "s3://s3.example.com/bucket",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeURL(tt.input)
			if got != RepoID(tt.want) {
				t.Errorf("NormalizeURL(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if again := NormalizeURL(string(got)); again != got {
				t.Errorf("NormalizeURL(%q) = %q, want the fixed point %q", got, again, got)
			}
		})
	}
}

// TestNormalizeURL_noUserInformation drops the user information of each scheme:// URL other than ssh://.
func TestNormalizeURL_noUserInformation(t *testing.T) {
	cases := map[string]string{
		"https://User:ToK@Host.example/o/r.git":  "https://host.example/o/r",
		"https://user@host.example/o/r":          "https://host.example/o/r",
		"HTTP://user:tok@host.example:8080/o/r/": "http://host.example:8080/o/r",
		"https://a@b:tok@host.example/o/r":       "https://host.example/o/r",
		"https://user:tok@host.example":          "https://host.example",
		"https://host.example/o/r@x":             "https://host.example/o/r@x",
		"ssh://git@host.example/o/r.git":         "ssh://git@host.example/o/r",
		"SSH://Git@Host.example:22/o/r":          "ssh://git@host.example:22/o/r",
		"git@host.example:o/r.git":               "https://host.example/o/r",
		"git+ssh://git@host.example/o/r.git":     "git+ssh://git@host.example/o/r",
		"SSH+GIT://Git@Host.example/o/r":         "ssh+git://git@host.example/o/r",
		"https://user:tok@":                      "",
		"https://host.example?x=a@other/o/r":     "https://host.example?x=a@other/o/r",
		"https://host.example#a@other/o/r":       "https://host.example#a@other/o/r",
	}
	for input, want := range cases {
		got := NormalizeURL(input)
		if got != RepoID(want) {
			t.Errorf("NormalizeURL(%q) = %q, want %q", input, got, want)
		}
		if again := NormalizeURL(string(got)); again != got {
			t.Errorf("NormalizeURL(%q) = %q, want the fixed point %q", got, again, got)
		}
	}
}

// TestNormalizeURL_spellings folds every spelling of one repository to one identity.
func TestNormalizeURL_spellings(t *testing.T) {
	want := "https://github.com/user/repo"
	spellings := []string{
		"https://github.com/user/repo",
		"https://github.com/user/repo.git",
		"https://github.com/user/repo/",
		"https://github.com/user/repo.git/",
		"https://GitHub.com/user/repo",
		"git@github.com:user/repo",
		"git@github.com:user/repo.git",
		"  https://github.com/user/repo.git  ",
	}
	for _, spelling := range spellings {
		if got := NormalizeURL(spelling); got != RepoID(want) {
			t.Errorf("NormalizeURL(%q) = %q, want %q", spelling, got, want)
		}
	}
	if got := NormalizeURL("http://github.com/user/repo"); got == RepoID(want) {
		t.Errorf("NormalizeURL kept http and https as one identity: %q", got)
	}
}

// TestNormalizeURL_localIdentity keeps a local: identity as it is, with only its outer spaces removed: x.git and x are two directories.
func TestNormalizeURL_localIdentity(t *testing.T) {
	cases := map[string]string{
		"local:/p/x.git":        "local:/p/x.git",
		"local:/p/x.git/":       "local:/p/x.git/",
		"  local:/p/x  ":        "local:/p/x",
		"local:~/p/My Repo.git": "local:~/p/My Repo.git",
		"local:/P/X":            "local:/P/X",
	}
	for input, want := range cases {
		got := NormalizeURL(input)
		if got != RepoID(want) {
			t.Errorf("NormalizeURL(%q) = %q, want %q", input, got, want)
		}
		if again := NormalizeURL(string(got)); again != got {
			t.Errorf("NormalizeURL(%q) = %q, want the fixed point %q", got, again, got)
		}
	}
}

func TestExtractDomain(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "github https",
			input: "https://github.com/user/repo",
			want:  "github.com",
		},
		{
			name:  "gitlab https",
			input: "https://gitlab.com/user/repo",
			want:  "gitlab.com",
		},
		{
			name:  "ssh format",
			input: "git@github.com:user/repo.git",
			want:  "github.com",
		},
		{
			name:  "custom domain",
			input: "https://git.mycompany.com/team/project",
			want:  "git.mycompany.com",
		},
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractDomain(tt.input)
			if got != tt.want {
				t.Errorf("ExtractDomain(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestDetectHost(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  HostingService
	}{
		{"github", "https://github.com/user/repo", HostGitHub},
		{"gitlab", "https://gitlab.com/user/repo", HostGitLab},
		{"bitbucket", "https://bitbucket.org/user/repo", HostBitbucket},
		{"codeberg", "https://codeberg.org/user/repo", HostGitea},
		{"self-hosted gitlab", "https://gitlab.mycompany.com/user/repo", HostGitLab},
		{"self-hosted bitbucket", "https://bitbucket.mycompany.com/user/repo", HostBitbucket},
		{"self-hosted gitea", "https://gitea.myserver.com/user/repo", HostGitea},
		{"unknown returns unknown", "https://git.example.com/user/repo", HostUnknown},
		{"empty", "", HostUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetectHost(tt.input)
			if got != tt.want {
				t.Errorf("DetectHost(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseRepo(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantOwner string
		wantRepo  string
		wantNil   bool
	}{
		{
			name:      "github https",
			input:     "https://github.com/user/repo",
			wantOwner: "user",
			wantRepo:  "repo",
		},
		{
			name:      "ssh format",
			input:     "git@github.com:org/project.git",
			wantOwner: "org",
			wantRepo:  "project",
		},
		{
			name:      "with .git suffix",
			input:     "https://github.com/user/repo.git",
			wantOwner: "user",
			wantRepo:  "repo",
		},
		{
			name:    "empty string",
			input:   "",
			wantNil: true,
		},
		{
			name:    "bare domain",
			input:   "https://github.com",
			wantNil: true,
		},
		{
			name:    "domain with single path",
			input:   "https://github.com/user",
			wantNil: true,
		},
		{
			name:    "s3 bucket-only authority is invalid",
			input:   "s3://mybucket/team/repo",
			wantNil: true,
		},
		{
			name:      "s3 endpoint host form",
			input:     "s3://nyc3.digitaloceanspaces.com/mybucket/team/repo",
			wantOwner: "mybucket",
			wantRepo:  "repo",
		},
		{
			name:    "s3 host form without bucket",
			input:   "s3://nyc3.digitaloceanspaces.com",
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseRepo(tt.input)
			if tt.wantNil {
				if got != nil {
					t.Errorf("ParseRepo(%q) = %+v, want nil", tt.input, got)
				}
				return
			}
			if got == nil {
				t.Fatalf("ParseRepo(%q) = nil, want non-nil", tt.input)
			}
			if got.Owner != tt.wantOwner {
				t.Errorf("Owner = %q, want %q", got.Owner, tt.wantOwner)
			}
			if got.Repo != tt.wantRepo {
				t.Errorf("Repo = %q, want %q", got.Repo, tt.wantRepo)
			}
		})
	}
}

func TestGetDisplayName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"github url", "https://github.com/user/myrepo", "myrepo"},
		{"with hash fragment", "https://github.com/user/repo#branch:main", "repo"},
		{"ssh url", "git@github.com:org/project.git", "project"},
		{"invalid url returns raw", "not-a-url", "not-a-url"},
		{"bare domain returns raw", "https://github.com", "https://github.com"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GetDisplayName(tt.input)
			if got != tt.want {
				t.Errorf("GetDisplayName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestGetFullDisplayName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"github url", "https://github.com/user/repo", "user/repo"},
		{"with hash fragment", "https://github.com/org/proj#commit:abc123456789", "org/proj"},
		{"invalid url returns raw", "not-a-url", "not-a-url"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GetFullDisplayName(tt.input)
			if got != tt.want {
				t.Errorf("GetFullDisplayName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestBranchURL(t *testing.T) {
	tests := []struct {
		name    string
		repoURL string
		branch  string
		want    string
	}{
		{"github", "https://github.com/user/repo", "main", "https://github.com/user/repo/tree/main"},
		{"gitlab", "https://gitlab.com/user/repo", "develop", "https://gitlab.com/user/repo/-/tree/develop"},
		{"bitbucket", "https://bitbucket.org/user/repo", "main", "https://bitbucket.org/user/repo/src/main"},
		{"codeberg/gitea", "https://codeberg.org/user/repo", "main", "https://codeberg.org/user/repo/src/branch/main"},
		{"empty branch defaults to main", "https://github.com/user/repo", "", "https://github.com/user/repo/tree/main"},
		{"empty repo url", "", "main", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BranchURL(tt.repoURL, tt.branch)
			if got != tt.want {
				t.Errorf("BranchURL(%q, %q) = %q, want %q", tt.repoURL, tt.branch, got, tt.want)
			}
		})
	}
}

func TestCommitURL(t *testing.T) {
	tests := []struct {
		name    string
		repoURL string
		hash    string
		want    string
	}{
		{"github", "https://github.com/user/repo", "abc123", "https://github.com/user/repo/commit/abc123"},
		{"gitlab", "https://gitlab.com/user/repo", "abc123", "https://gitlab.com/user/repo/-/commit/abc123"},
		{"bitbucket", "https://bitbucket.org/user/repo", "abc123", "https://bitbucket.org/user/repo/commits/abc123"},
		{"empty hash", "https://github.com/user/repo", "", ""},
		{"empty repo url", "", "abc123", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CommitURL(tt.repoURL, tt.hash)
			if got != tt.want {
				t.Errorf("CommitURL(%q, %q) = %q, want %q", tt.repoURL, tt.hash, got, tt.want)
			}
		})
	}
}

func TestExtractDomain_malformedURL(t *testing.T) {
	got := ExtractDomain("://invalid")
	if got != "" {
		t.Errorf("ExtractDomain() = %q, want empty", got)
	}
}

func TestParseRepo_singlePathSegment(t *testing.T) {
	got := ParseRepo("https://github.com/solo")
	if got != nil {
		t.Errorf("ParseRepo() = %+v, want nil for single path segment", got)
	}
}

// TestTextWithoutUserInformation removes the user information of each URL in a text, and keeps each other text.
func TestTextWithoutUserInformation(t *testing.T) {
	cases := map[string]string{
		"target post not found: https://user:tok@host.example/o/r#commit:abc": "target post not found: https://host.example/o/r#commit:abc",
		`origin "https://u:tok@host.example/o/r.git", not "x"`:                `origin "https://host.example/o/r.git", not "x"`,
		"a https://a:t1@h.example/r and http://b:t2@h.example":                "a https://h.example/r and http://h.example",
		"ssh://git@host.example/o/r keeps its user":                           "ssh://git@host.example/o/r keeps its user",
		"mail a@b.example, see https://host.example/o/r@x":                    "mail a@b.example, see https://host.example/o/r@x",
		"no URL": "no URL",
	}
	for text, want := range cases {
		if got := TextWithoutUserInformation(text); got != want {
			t.Errorf("TextWithoutUserInformation(%q) = %q, want %q", text, got, want)
		}
	}
}

// TestWithoutUserInformation_s3 removes the user information of an s3:// URL, as of each scheme other than ssh, in a URL and in a text.
func TestWithoutUserInformation_s3(t *testing.T) {
	const want = "s3://s3.example.com/bucket/repo"
	for _, url := range []string{"s3://key:secret@s3.example.com/bucket/repo", "S3://key:secret@s3.example.com/bucket/repo"} {
		if got, removed := StripUserInformation(Address(url)); !removed || !strings.EqualFold(string(got), want) {
			t.Errorf("StripUserInformation(%q) = %q, %v, want %q, true", url, got, removed, want)
		}
	}
	if got := TextWithoutUserInformation("push to s3://key:secret@s3.example.com/bucket/repo failed"); strings.Contains(got, "secret") {
		t.Errorf("TextWithoutUserInformation = %q, want no user information", got)
	}
}

// TestIdentityWithoutScheme removes the scheme of an identity and keeps a local: identity and a path as they are.
func TestIdentityWithoutScheme(t *testing.T) {
	for in, want := range map[RepoID]string{
		"https://gitlab.com/group/sub/app": "gitlab.com/group/sub/app",
		"ssh://git@forge.example/team/app": "git@forge.example/team/app",
		"s3://s3.example.com/bucket/app":   "s3.example.com/bucket/app",
		"local:/tmp/some/dir":              "local:/tmp/some/dir",
		"/tmp/some/dir":                    "/tmp/some/dir",
		"":                                 "",
	} {
		if got := IdentityWithoutScheme(in); got != want {
			t.Errorf("IdentityWithoutScheme(%q) = %q, want %q", in, got, want)
		}
	}
}
