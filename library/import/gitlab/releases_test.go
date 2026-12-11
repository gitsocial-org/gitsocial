// releases_test.go - FetchReleases and FetchSocial against the fake GitLab endpoints
package gitlab

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	importpkg "github.com/gitsocial-org/gitsocial/library/import"
)

// releasesJSON holds a release with assets, one with no name, and one with alternate asset names.
const releasesJSON = `[
	{"tag_name":"v1.2.0","name":"Widgets 1.2.0","description":"Notes",
	 "released_at":"2024-06-15T12:00:00Z","author":{"username":"alice"},
	 "assets":{"links":[
		{"name":"widgets_linux_amd64.tar.gz","url":"https://example.com/a"},
		{"name":"checksums.txt","url":"https://example.com/b"},
		{"name":"widgets.spdx.json","url":"https://example.com/c"}]}},
	{"tag_name":"v1.1.0","name":"","description":"",
	 "released_at":"2024-05-01T12:00:00Z","author":{"username":"bob"},
	 "assets":{"links":[]}},
	{"tag_name":"v1.0.0","name":"Widgets 1.0.0","description":"",
	 "released_at":"2024-04-01T12:00:00Z","author":{"username":"dave"},
	 "assets":{"links":[
		{"name":"widgets.sha256","url":"https://example.com/d"},
		{"name":"bom.cdx.xml","url":"https://example.com/e"}]}}
]`

// releaseRoutes serves the release and user endpoints FetchReleases walks.
func releaseRoutes(t *testing.T, releases http.HandlerFunc) http.HandlerFunc {
	return routed(t,
		glRoute{"/releases", releases},
		glRoute{"/users", usersRoute()},
	)
}

// releasePageJSON builds a one-release page for the pagination tests.
func releasePageJSON(tag, releasedAt string) string {
	return fmt.Sprintf(`{"tag_name":%q,"name":%q,"description":"","released_at":%q,
		"author":{"username":"alice"},"assets":{"links":[]}}`, tag, tag, releasedAt)
}

func TestFetchReleases(t *testing.T) {
	server := newGLServer(t, releaseRoutes(t, jsonRoute(releasesJSON)))
	adapter := newTestAdapter(server)

	plan, err := adapter.FetchReleases(importpkg.FetchOptions{})
	if err != nil {
		t.Fatalf("FetchReleases() error = %v", err)
	}
	if len(plan.Releases) != 3 {
		t.Fatalf("releases = %d, want 3", len(plan.Releases))
	}

	latest := plan.Releases[0]
	if latest.ExternalID != "v1.2.0" || latest.Tag != "v1.2.0" || latest.Version != "1.2.0" {
		t.Errorf("release 1 ids = %+v", latest)
	}
	if latest.Name != "Widgets 1.2.0" || latest.Body != "Notes" {
		t.Errorf("release 1 name = %q, body = %q", latest.Name, latest.Body)
	}
	if !latest.CreatedAt.Equal(time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("release 1 created = %v", latest.CreatedAt)
	}
	if latest.AuthorName != "Alice Example" || latest.AuthorEmail != "alice@example.com" {
		t.Errorf("release 1 author = %q / %q", latest.AuthorName, latest.AuthorEmail)
	}
	if len(latest.Artifacts) != 1 || latest.Artifacts[0] != "widgets_linux_amd64.tar.gz" {
		t.Errorf("release 1 artifacts = %v, want the archive only", latest.Artifacts)
	}
	if latest.Checksums != "checksums.txt" || latest.SBOM != "widgets.spdx.json" {
		t.Errorf("release 1 checksums = %q, sbom = %q", latest.Checksums, latest.SBOM)
	}
	if latest.ArtifactURL != "" {
		t.Errorf("release 1 artifact URL = %q, want none for links of other names", latest.ArtifactURL)
	}

	// A release with no name falls back to its tag.
	if plan.Releases[1].Name != "v1.1.0" {
		t.Errorf("release 2 name = %q, want the tag", plan.Releases[1].Name)
	}
	if len(plan.Releases[1].Artifacts) != 0 {
		t.Errorf("release 2 artifacts = %v, want none", plan.Releases[1].Artifacts)
	}
	if plan.Releases[2].Checksums != "widgets.sha256" || plan.Releases[2].SBOM != "bom.cdx.xml" {
		t.Errorf("release 3 checksums = %q, sbom = %q", plan.Releases[2].Checksums, plan.Releases[2].SBOM)
	}
}

func TestFetchReleases_FollowsNextPageHeader(t *testing.T) {
	pages := pagedRoute(
		"["+releasePageJSON("v2.0.0", "2024-06-15T12:00:00Z")+"]",
		"["+releasePageJSON("v1.9.0", "2024-05-15T12:00:00Z")+"]",
	)
	server := newGLServer(t, releaseRoutes(t, pages))
	adapter := newTestAdapter(server)

	var progress int
	plan, err := adapter.FetchReleases(importpkg.FetchOptions{OnFetchProgress: func(n int) { progress = n }})
	if err != nil {
		t.Fatalf("FetchReleases() error = %v", err)
	}
	if len(plan.Releases) != 2 {
		t.Fatalf("releases = %d, want 2 across both pages", len(plan.Releases))
	}
	if progress != 2 {
		t.Errorf("progress = %d, want 2", progress)
	}
	lists := server.all("/releases")
	if len(lists) != 2 || lists[1].query.Get("page") != "2" {
		t.Errorf("release requests = %d, second page query = %q", len(lists), lists[1].query.Get("page"))
	}
	if got := lists[0].query.Get("order_by"); got != "released_at" {
		t.Errorf("order_by = %q, want released_at", got)
	}
}

func TestFetchReleases_LimitStopsPaging(t *testing.T) {
	pages := pagedRoute(
		"["+releasePageJSON("v3.0.0", "2024-06-15T12:00:00Z")+"]",
		"["+releasePageJSON("v2.0.0", "2024-05-15T12:00:00Z")+"]",
		"["+releasePageJSON("v1.0.0", "2024-04-15T12:00:00Z")+"]",
	)
	server := newGLServer(t, releaseRoutes(t, pages))
	adapter := newTestAdapter(server)

	plan, err := adapter.FetchReleases(importpkg.FetchOptions{Limit: 2})
	if err != nil {
		t.Fatalf("FetchReleases() error = %v", err)
	}
	if len(plan.Releases) != 2 {
		t.Fatalf("releases = %d, want the 2 the limit allows", len(plan.Releases))
	}
	if got := server.count("/releases"); got != 2 {
		t.Errorf("release requests = %d, want 2 (paging stops at the limit)", got)
	}
}

func TestFetchReleases_DecodesUpdatedAt(t *testing.T) {
	const editedRelease = `[{"tag_name":"v4.0.0","name":"Edited","description":"",
		"released_at":"2024-06-15T12:00:00Z","updated_at":"2024-07-02T08:30:00Z",
		"author":{"username":"alice"},"assets":{"links":[]}}]`
	server := newGLServer(t, releaseRoutes(t, jsonRoute(editedRelease)))
	adapter := newTestAdapter(server)

	plan, err := adapter.FetchReleases(importpkg.FetchOptions{})
	if err != nil {
		t.Fatalf("FetchReleases() error = %v", err)
	}
	// An unchanged release is skipped on re-import only when its UpdatedAt reaches the mapping.
	if !plan.Releases[0].UpdatedAt.Equal(time.Date(2024, 7, 2, 8, 30, 0, 0, time.UTC)) {
		t.Errorf("release UpdatedAt = %v, want the platform timestamp", plan.Releases[0].UpdatedAt)
	}
}

// TestFetchReleases_blankNameTakesTheTag: a release whose name is empty or only space characters gets its tag as its name.
func TestFetchReleases_blankNameTakesTheTag(t *testing.T) {
	for _, name := range []string{"", "  ", "\t"} {
		release := fmt.Sprintf(`[{"tag_name":"v4.0.0","name":%q,"description":"",
			"released_at":"2024-06-15T12:00:00Z","author":{"username":"alice"},"assets":{"links":[]}}]`, name)
		server := newGLServer(t, releaseRoutes(t, jsonRoute(release)))
		plan, err := newTestAdapter(server).FetchReleases(importpkg.FetchOptions{})
		if err != nil {
			t.Fatalf("FetchReleases() error = %v", err)
		}
		if len(plan.Releases) != 1 || plan.Releases[0].Name != "v4.0.0" {
			t.Errorf("name %q: releases = %+v, want the name v4.0.0", name, plan.Releases)
		}
	}
}

func TestFetchReleases_FiltersBySinceAndMapping(t *testing.T) {
	since := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	server := newGLServer(t, releaseRoutes(t, jsonRoute(releasesJSON)))
	adapter := newTestAdapter(server)

	plan, err := adapter.FetchReleases(importpkg.FetchOptions{
		Since:           &since,
		SkipExternalIDs: map[string]bool{"release:v1.2.0": true},
	})
	if err != nil {
		t.Fatalf("FetchReleases() error = %v", err)
	}
	if plan.Filtered != 1 {
		t.Errorf("Filtered = %d, want 1 (the release before --since)", plan.Filtered)
	}
	if len(plan.Releases) != 1 || plan.Releases[0].Tag != "v1.1.0" {
		t.Errorf("releases = %+v, want only v1.1.0", plan.Releases)
	}
}

func TestFetchReleases_PropagatesError(t *testing.T) {
	server := newGLServer(t, releaseRoutes(t, statusRoute(http.StatusNotFound, `{"message":"404 Project Not Found"}`)))
	adapter := newTestAdapter(server)

	_, err := adapter.FetchReleases(importpkg.FetchOptions{})
	if err == nil {
		t.Fatal("FetchReleases() error = nil, want the not-found failure")
	}
	if !strings.Contains(err.Error(), "fetch releases") || !strings.Contains(err.Error(), "404") {
		t.Errorf("error = %v, want the fetch context and the status", err)
	}
}

func TestFetchReleases_ReturnsAPageFailure(t *testing.T) {
	server := newGLServer(t, releaseRoutes(t, failingPageRoute("["+releasePageJSON("v2.0.0", "2024-06-15T12:00:00Z")+"]")))
	adapter := newTestAdapter(server)

	_, err := adapter.FetchReleases(importpkg.FetchOptions{})
	if err == nil {
		t.Fatal("FetchReleases() error = nil, want the second page failure")
	}
	if !strings.Contains(err.Error(), "fetch releases") || !strings.Contains(err.Error(), "404") {
		t.Errorf("error = %v, want the fetch context and the status", err)
	}
}

func TestFetchReleases_RejectsMalformedBody(t *testing.T) {
	server := newGLServer(t, releaseRoutes(t, jsonRoute(`[{"tag_name":]`)))
	adapter := newTestAdapter(server)

	if _, err := adapter.FetchReleases(importpkg.FetchOptions{}); err == nil {
		t.Fatal("FetchReleases() error = nil, want a decode failure")
	}
}

func TestFetchSocial(t *testing.T) {
	server := newGLServer(t, routed(t))
	adapter := newTestAdapter(server)

	plan, err := adapter.FetchSocial(importpkg.FetchOptions{})
	if err != nil {
		t.Fatalf("FetchSocial() error = %v", err)
	}
	if len(plan.Posts) != 0 || len(plan.Comments) != 0 || plan.Filtered != 0 {
		t.Errorf("plan = %+v, want an empty plan (GitLab has no discussions)", plan)
	}
	if len(server.requests()) != 0 {
		t.Errorf("requests = %v, want none", server.requests())
	}
}

// TestImportRelease_versionOfTheTag: the version of an imported release is the version of its tag by resolve.VersionOf: vault gives none, 1.0.0 gives 1.0.0, v1.0.0 gives 1.0.0.
func TestImportRelease_versionOfTheTag(t *testing.T) {
	page := "[" + releasePageJSON("vault", "2024-06-15T12:00:00Z") + "," + releasePageJSON("1.0.0", "2024-06-14T12:00:00Z") + "," + releasePageJSON("v1.0.0", "2024-06-13T12:00:00Z") + "]"
	server := newGLServer(t, releaseRoutes(t, jsonRoute(page)))
	plan, err := newTestAdapter(server).FetchReleases(importpkg.FetchOptions{})
	if err != nil {
		t.Fatalf("FetchReleases() error = %v", err)
	}
	want := map[string]string{"vault": "", "1.0.0": "1.0.0", "v1.0.0": "1.0.0"}
	if len(plan.Releases) != len(want) {
		t.Fatalf("releases = %d, want %d", len(plan.Releases), len(want))
	}
	for _, r := range plan.Releases {
		if r.Version != want[r.Tag] {
			t.Errorf("the version of the tag %q = %q, want %q", r.Tag, r.Version, want[r.Tag])
		}
	}
}

// TestFetchReleases_assetFieldsOutOfArtifacts keeps the one checksum name and the one SBOM name out of artifacts, and each other asset link name in it.
func TestFetchReleases_assetFieldsOutOfArtifacts(t *testing.T) {
	const page = `[{"tag_name":"v1.0.0","name":"One","description":"","released_at":"2024-06-15T12:00:00Z",
		"author":{"username":"alice"},"assets":{"links":[
		{"name":"app.tar.gz","url":"https://example.com/a"},{"name":"checksums.txt","url":"https://example.com/b"},
		{"name":"app.spdx.json","url":"https://example.com/c"},{"name":"app.cdx.json","url":"https://example.com/d"}]}}]`
	server := newGLServer(t, releaseRoutes(t, jsonRoute(page)))
	plan, err := newTestAdapter(server).FetchReleases(importpkg.FetchOptions{})
	if err != nil || len(plan.Releases) != 1 {
		t.Fatalf("FetchReleases() = %+v, %v, want one release", plan, err)
	}
	r := plan.Releases[0]
	if r.Checksums != "checksums.txt" || r.SBOM != "app.cdx.json" || strings.Join(r.Artifacts, ",") != "app.tar.gz,app.spdx.json" {
		t.Errorf("checksums %q, sbom %q, artifacts %v, want checksums.txt, app.cdx.json and the two other names", r.Checksums, r.SBOM, r.Artifacts)
	}
}

// TestFetchReleases_artifactURLOfOneDirectory writes the directory of the asset links as artifact-url only when each link is that directory, a slash and its name.
func TestFetchReleases_artifactURLOfOneDirectory(t *testing.T) {
	const dir = "https://downloads.example/app/v1"
	link := func(name, url string) string { return fmt.Sprintf(`{"name":%q,"url":%q}`, name, url) }
	cases := []struct {
		name, links, want string
	}{
		{"each link in one directory", link("app.tar.gz", dir+"/app.tar.gz") + "," + link("checksums.txt", dir+"/checksums.txt"), dir},
		{"two directories", link("app.tar.gz", dir+"/app.tar.gz") + "," + link("checksums.txt", "https://downloads.example/other/checksums.txt"), ""},
		{"a different name", link("app.tar.gz", dir+"/app-linux.tar.gz"), ""},
		{"an encoded name", link("app 1.tar.gz", dir+"/app%201.tar.gz"), ""},
		{"no links", "", ""},
	}
	for _, c := range cases {
		page := fmt.Sprintf(`[{"tag_name":"v1.0.0","name":"One","description":"","released_at":"2024-06-15T12:00:00Z",
			"author":{"username":"alice"},"assets":{"links":[%s]}}]`, c.links)
		server := newGLServer(t, releaseRoutes(t, jsonRoute(page)))
		plan, err := newTestAdapter(server).FetchReleases(importpkg.FetchOptions{})
		if err != nil || len(plan.Releases) != 1 {
			t.Fatalf("%s: FetchReleases() = %+v, %v, want one release", c.name, plan, err)
		}
		if got := plan.Releases[0].ArtifactURL; got != c.want {
			t.Errorf("%s: artifact-url = %q, want %q", c.name, got, c.want)
		}
	}
}
