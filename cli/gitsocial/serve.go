// serve.go - CLI command that serves the site of the workspace from a loopback bucket
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/localbucket"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

const (
	serveRemote      = "gitsocial-serve"
	serveBucket      = "gitsocial"
	serveDefaultAddr = "127.0.0.1:4747"
	serveInterval    = 2 * time.Second
)

// newServeCmd creates the serve command.
func newServeCmd() *cobra.Command {
	var addr string
	var fetchOn bool
	cmd := &cobra.Command{
		Use:         "serve",
		Annotations: needs(needsRepository),
		Short:       "Serve the site of the workspace on loopback",
		Long: `Show the site of the workspace in a browser. serve starts a loopback
bucket in the process, pushes the workspace to it and serves the site
app from the bucket. The code branches that it sends are the default
branch, the checked-out branch and the heads of open pull requests. A
checkout, a change to a branch, a tag or a state ref, and each fetch
push again, and each push asks the forge and the domain sources for
the signature records. It fetches on start and then every
fetch.auto.interval seconds, so a new item from origin or a followed
repository reaches the site; --fetch=false turns the fetch off. The
site has no HTML pages. Ctrl-C stops it.

The bucket is at <cache-dir>/serve/<hash>/ and stays between runs, so
the next start pushes the difference. The remote gitsocial-serve is in
the environment of the serve process only; serve writes no git config,
and it deletes the tracking refs of the remote on exit. A push to the
bucket runs no git hook and is a forced push, so a rewritten default
branch or checked-out branch replaces the branch of the bucket.

Examples:
  gitsocial serve                     # serving http://127.0.0.1:4747/gitsocial/<repo>/
  gitsocial serve --addr 127.0.0.1:8080
  gitsocial serve --fetch=false       # push on ref changes only`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if err := runServe(ctx, GetConfig(cmd), addr, serveFetchInterval(fetchOn), cmd.OutOrStdout(), cmd.ErrOrStderr()); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&addr, "addr", serveDefaultAddr, "Listen address")
	cmd.Flags().BoolVar(&fetchOn, "fetch", true, "Fetch on start and every fetch.auto.interval seconds")
	return cmd
}

// serveFetchInterval returns the fetch interval of serve from the fetch.auto.interval setting and at least 60 seconds, because serve has no back-off; zero when the fetch is off.
func serveFetchInterval(on bool) time.Duration {
	if !on {
		return 0
	}
	s, err := settings.Load("")
	if err != nil || s.Fetch.AutoInterval <= 0 {
		return 300 * time.Second
	}
	return max(time.Duration(s.Fetch.AutoInterval)*time.Second, time.Minute)
}

// runServe serves the bucket on addr, pushes the workspace to it and again on each ref change until ctx ends, then drops the tracking refs; a fetchEvery above zero fetches on start and on that interval.
func runServe(ctx context.Context, cfg *Config, addr string, fetchEvery time.Duration, out, errOut io.Writer) error {
	root, err := git.GetRootDir(cfg.WorkDir)
	if err != nil {
		return fmt.Errorf("resolve the workspace root: %w", err)
	}
	if name := filepath.Base(root); !serveNameIsPrefix(name) {
		return fmt.Errorf("the directory name %q cannot be a bucket prefix: rename the directory", name)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: choose another port with --addr: %w", addr, err)
	}
	bucketRoot := client.ServeDir(cfg.CacheDir, root)
	if err := os.MkdirAll(bucketRoot, 0o755); err != nil {
		ln.Close()
		return fmt.Errorf("create %s: %w", bucketRoot, err)
	}
	server := &http.Server{Handler: localbucket.Handler(bucketRoot), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(ln) }() // Serve ends with ErrServerClosed on Close
	defer server.Close()
	host := serveHost(ln.Addr())
	path := serveBucket + "/" + filepath.Base(root)
	if err := applyServeEnv(host, "s3://"+host+"/"+path); err != nil {
		return err
	}
	siteURL := "http://" + host + "/" + path + "/"
	removeURL, err := writeServeURL(client.ServeURLPath(cfg.CacheDir, root), siteURL)
	if err != nil {
		return err
	}
	defer removeURL()
	push := func() { servePush(ctx, root, cfg.CacheDir, errOut) }
	var fetches atomic.Int64
	var branch string
	last := serveSnapshot(root, &fetches, &branch)
	push()
	fmt.Fprint(out, serveBanner(siteURL, out == io.Writer(os.Stdout) && isatty.IsTerminal(os.Stdout.Fd()), os.Getenv("NO_COLOR") == ""))
	if fetchEvery > 0 {
		go fetchLoop(ctx, fetchEvery, &fetches, func() { serveFetch(root, cfg.CacheDir, errOut) })
	}
	watchRefs(ctx, serveInterval, last, func() string { return serveSnapshot(root, &fetches, &branch) }, push)
	client.DeleteTrackingRefs(gitmsg.ReadWorkspace(root), serveRemote)
	return nil
}

// serveNameIsPrefix reports whether a directory name is the exact prefix of the serve bucket address that holds it.
func serveNameIsPrefix(name string) bool {
	_, bucket, prefix, err := objstore.ParseS3URL("s3://127.0.0.1:1/" + serveBucket + "/" + name)
	return err == nil && bucket == serveBucket && prefix == name+"/"
}

// writeServeURL writes the pid and the served base URL to path for the click target of a desktop message, and returns the function that removes the file while it holds this entry.
func writeServeURL(path, url string) (func(), error) {
	entry := client.ServeURLEntry(os.Getpid(), url)
	if err := os.WriteFile(path, []byte(entry), 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}
	return func() {
		if data, err := os.ReadFile(path); err == nil && string(data) == entry {
			_ = os.Remove(path) // a file that is gone already is the goal
		}
	}, nil
}

// serveBanner returns the line that tells the site URL: a block on a terminal, with colors when color is set, and the plain serving line for a pipe.
func serveBanner(url string, terminal, color bool) string {
	if !terminal {
		return "serving " + url + "\n"
	}
	bold, green, cyan, dim, reset := "\033[1m", "\033[32m", "\033[36m", "\033[2m", "\033[0m"
	if !color {
		bold, green, cyan, dim, reset = "", "", "", "", ""
	}
	return "\n  " + bold + "gitsocial serve" + reset + "\n\n" +
		"  " + green + "➜" + reset + "  " + bold + "Local:" + reset + "  " + cyan + url + reset + "\n" +
		"  " + green + "➜" + reset + "  " + dim + "Ctrl-C stops the server; a ref change pushes again" + reset + "\n\n"
}

// refsSnapshot returns the names and tips of the branches, tags and state refs, or "" when git cannot list them.
func refsSnapshot(root string) string {
	out, err := git.RefTips(root, "refs/heads", "refs/tags", "refs/gitmsg")
	if err != nil {
		return ""
	}
	return out
}

// serveSnapshot returns the refs snapshot of the root with the count of the fetches and the checked-out branch, so a fetch or a checkout with no ref change also moves it; branch keeps the last name while no code branch is checked out.
func serveSnapshot(root string, fetches *atomic.Int64, branch *string) string {
	if current := serveCheckedOutBranch(root); current != "" {
		*branch = current
	}
	return refsSnapshot(root) + "\nfetches " + strconv.FormatInt(fetches.Load(), 10) + "\nbranch " + *branch
}

// serveCheckedOutBranch returns the checked-out code branch, or "" for a detached head and a gitmsg/* branch.
func serveCheckedOutBranch(root string) string {
	name := git.CheckedOutBranch(root)
	if strings.HasPrefix(name, "gitmsg/") {
		return ""
	}
	return name
}

// serveBranches returns the code branches that serve sends by their tip: the default branch and the checked-out branch.
func serveBranches(root string) []string {
	var names []string
	if name, err := git.DefaultBranch(root); err == nil && name != "" {
		names = append(names, name)
	}
	if name := serveCheckedOutBranch(root); name != "" {
		names = append(names, name)
	}
	return names
}

// watchRefs polls the snapshot every interval and runs push on each change until ctx ends; one push runs at a time, and a change during a push gives one more push after it.
func watchRefs(ctx context.Context, interval time.Duration, last string, snapshot func() string, push func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		current := snapshot()
		if current == last {
			continue
		}
		last = current
		push()
	}
}

// fetchLoop runs fetch at once and then every interval until ctx ends, and adds one to the count of the fetches after each.
func fetchLoop(ctx context.Context, interval time.Duration, fetches *atomic.Int64, fetch func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		fetch()
		fetches.Add(1)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// serveFetch runs the fetch sequence in the workspace mode of the origin and reports a failure; the new items reach the site through the ref watch, and no desktop message is sent.
func serveFetch(root, cacheDir string, errOut io.Writer) {
	allBranches := false
	ws := gitmsg.ReadWorkspace(root)
	if originURL := protocol.IdentityOf(ws.Address); originURL != "" {
		allBranches = settings.GetWorkspaceMode(originURL) == "*"
	}
	_, res, forkStats := client.Fetch(ws, cacheDir, client.FetchOptions{FetchAllBranches: allBranches})
	logForkErrors(forkStats)
	if !res.Success && res.Error != nil {
		fmt.Fprint(errOut, serveFetchLine(res.Error.Text()))
	}
}

// serveFetchLine returns the stderr line of a failed fetch of serve, each URL in it with no user information, as PrintError gives it.
func serveFetchLine(text string) string {
	return "gitsocial: fetch: " + protocol.TextWithoutUserInformation(text) + "\n"
}

// serveHost returns the host and port a client reaches the listener at; an unspecified address answers on loopback.
func serveHost(addr net.Addr) string {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || !tcp.IP.IsUnspecified() {
		return addr.String()
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(tcp.Port))
}

// serveConfigPairs returns the git config of the serve remote: its URL, its fetch refspec, the site overrides, the site switch and an empty hooks path.
func serveConfigPairs(remoteURL string) [][2]string {
	return [][2]string{
		{"remote." + serveRemote + ".url", remoteURL},
		{"remote." + serveRemote + ".fetch", "+refs/heads/*:refs/remotes/" + serveRemote + "/*"},
		{"remote." + serveRemote + "." + objstore.SiteOverridePublishKey, "true"},
		{"remote." + serveRemote + "." + objstore.SiteOverridePagesKey, "false"},
		{"gitsocial.pushSite", "true"},
		{"core.hooksPath", os.DevNull},
	}
}

// applyServeEnv puts the serve remote into the process environment after the config entries already there, with placeholder keys when the host has none.
func applyServeEnv(host, remoteURL string) error {
	for _, entry := range git.AppendConfigEnv(os.Environ(), serveConfigPairs(remoteURL)...) {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !strings.HasPrefix(key, "GIT_CONFIG_") {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	if objstore.HasCredentials(host) {
		return nil
	}
	for _, key := range []string{"GITSOCIAL_S3_ACCESS_KEY", "GITSOCIAL_S3_SECRET_KEY"} {
		if err := os.Setenv(key, "serve"); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return nil
}

// serveSitePassCap bounds the pushes that finish a site bootstrap.
const serveSitePassCap = 16

// servePush pushes the workspace to the serve remote until the site is complete and reports a failure; the served build stays, and a stopped serve reports nothing.
func servePush(ctx context.Context, root, cacheDir string, errOut io.Writer) {
	progress, step, finish := objstore.WriterProgress(errOut)
	defer finish()
	onBranch := func(branch string, done, total int) { step(serveRemote+" "+branch, done, total) }
	for pass := 0; pass < serveSitePassCap; pass++ {
		res, err := client.Push(gitmsg.ReadWorkspace(root), serveRemote, client.Options{Force: true, CacheDir: cacheDir, Branches: serveBranches(root)}, onBranch, progress)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			fmt.Fprintf(errOut, "gitsocial: push: %v\n", err)
			return
		case res.Site.Err != nil:
			fmt.Fprintf(errOut, "gitsocial: site: %v\n", res.Site.Err)
			return
		case res.Site.Skipped != "":
			fmt.Fprintf(errOut, "gitsocial: site skipped: %s\n", res.Site.Skipped)
			return
		case res.Site.Complete:
			return
		}
	}
}
