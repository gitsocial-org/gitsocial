// doctor.go - The checks of the setup of a workspace: each reads one fact and reports it, and none repairs it
package client

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// The status of a check.
const (
	DoctorOK      = "ok"
	DoctorWarning = "warning"
	DoctorError   = "error"
)

// DoctorCheck is one entry of the report of Doctor; a check with more than one subject gives one entry for each subject with a problem.
type DoctorCheck struct {
	Check   string `json:"check"`
	Subject string `json:"subject,omitempty"`
	Status  string `json:"status"`
	Result  string `json:"result"`
	Repair  string `json:"repair,omitempty"`
}

// Doctor runs each check of the setup of the workspace in a fixed order; it uses no network, and its one write is the object of the test signature.
func Doctor(ws gitmsg.Workspace, cacheDir string) []DoctorCheck {
	return slices.Concat(
		checkUser(ws),
		checkSigning(ws),
		checkConfig(ws),
		checkCredentials(ws),
		checkPushRemote(ws),
		checkCache(cacheDir),
		checkRemotes(ws),
	)
}

// checkUser reports the email that each commit of the user needs.
func checkUser(ws gitmsg.Workspace) []DoctorCheck {
	if ws.Email == "" {
		return []DoctorCheck{{Check: "user", Status: DoctorError, Result: "no user.email", Repair: "git config user.email <email>"}}
	}
	return []DoctorCheck{{Check: "user", Status: DoctorOK, Result: ws.Email}}
}

// checkSigning reports the result of the test signature when the workspace signs and has a user.
func checkSigning(ws gitmsg.Workspace) []DoctorCheck {
	check := DoctorCheck{Check: "signing", Status: DoctorOK, Result: "the test signature passed"}
	if ws.Email == "" {
		check.Result = "skipped, no user.email"
	} else if !ws.Sign {
		check.Result = "off"
	} else if err := gitmsg.CheckSigning(ws); err != nil {
		check.Status, check.Result = DoctorError, errorLine(err)
	}
	return []DoctorCheck{check}
}

// checkConfig reports each config ref that cannot be read, else the extensions with and without a config and whether the personal repository exists.
func checkConfig(ws gitmsg.Workspace) []DoctorCheck {
	var initialized, absent []string
	var problems []DoctorCheck
	addProblem := func(subject string, err error) {
		problems = append(problems, DoctorCheck{Check: "config", Subject: subject, Status: DoctorError, Result: errorLine(err)})
	}
	for _, ext := range []string{"core", "social", "pm", "review", "release", "memo"} {
		config, err := gitmsg.ReadExtConfig(ws.Dir, ext)
		if err != nil {
			addProblem(ext, err)
		} else if _, ok := config["version"]; ok {
			initialized = append(initialized, ext)
		} else {
			absent = append(absent, ext)
		}
	}
	personal := "none"
	// The error is no config directory: PersonalRepoExists is then false too, so the result is none.
	if personalDir, err := settings.PersonalRepoPath(); err == nil && settings.PersonalRepoExists() {
		personal = "yes"
		if _, err := gitmsg.ReadExtConfig(personalDir, settings.PersonalConfigExt); err != nil {
			addProblem("personal", err)
		}
	}
	if len(problems) > 0 {
		return problems
	}
	return []DoctorCheck{{Check: "config", Status: DoctorOK, Result: "initialized: " + namesOrNone(initialized) + "; not initialized: " + namesOrNone(absent) + "; personal repository: " + personal}}
}

// checkCredentials reports each remote with an s3 push URL and no key pair, and a credentials file or an s3 address that cannot be read.
func checkCredentials(ws gitmsg.Workspace) []DoctorCheck {
	remotes, err := git.ListRemotes(ws.Dir)
	if err != nil {
		return []DoctorCheck{{Check: "credentials", Status: DoctorError, Result: errorLine(err)}}
	}
	remotes = slices.DeleteFunc(remotes, func(r git.Remote) bool { return !strings.HasPrefix(r.PushURL, "s3://") })
	if len(remotes) == 0 {
		return []DoctorCheck{{Check: "credentials", Status: DoctorOK, Result: "no s3 remote"}}
	}
	pushed, _ := git.ResolvePushRemotes(ws.Dir)
	names := make([]string, 0, len(remotes))
	var problems []DoctorCheck
	var fileErr error
	for _, r := range remotes {
		names = append(names, r.Name)
		host, _, _, err := objstore.ParseS3URL(r.PushURL)
		if err != nil {
			problems = append(problems, DoctorCheck{Check: "credentials", Subject: r.Name, Status: DoctorError, Result: errorLine(err)})
			continue
		}
		if fileErr != nil || objstore.HasCredentials(host) {
			continue
		}
		if _, fileErr = objstore.ReadCredentialsFile(); fileErr != nil {
			problems = append(problems, DoctorCheck{Check: "credentials", Subject: "credentials.json", Status: DoctorError, Result: errorLine(fileErr)})
			continue
		}
		problem := DoctorCheck{Check: "credentials", Subject: r.Name, Status: DoctorWarning, Result: "no key pair for " + host + ": a push to " + r.Name + " fails", Repair: "gitsocial config credentials set " + r.Name}
		if slices.Contains(pushed, r.Name) {
			problem.Status, problem.Result = DoctorError, "no key pair for "+host+": gitsocial push fails"
		}
		problems = append(problems, problem)
	}
	if len(problems) > 0 {
		return problems
	}
	return []DoctorCheck{{Check: "credentials", Status: DoctorOK, Result: "a key pair for each s3 remote: " + strings.Join(names, ", ")}}
}

// checkPushRemote reports the remotes of a default push, and a choice of them that the user did not make.
func checkPushRemote(ws gitmsg.Workspace) []DoctorCheck {
	if remotes, err := git.ListRemotes(ws.Dir); err == nil && len(remotes) == 0 {
		return []DoctorCheck{{Check: "push-remote", Status: DoctorOK, Result: "no remote"}}
	}
	names, resolution := git.ResolvePushRemotes(ws.Dir)
	check := DoctorCheck{Check: "push-remote", Status: DoctorOK, Result: strings.Join(names, " ")}
	problem := map[git.PushResolution]string{
		git.PushStale:     "gitsocial.pushRemote names no remote of this repository",
		git.PushAmbiguous: "more than one s3 remote and no default",
	}[resolution]
	if problem != "" {
		check.Status, check.Result, check.Repair = DoctorWarning, problem+": a push goes to "+check.Result, "gitsocial remote default <name>"
	}
	return []DoctorCheck{check}
}

// checkCache reports the place, the size and the counts of the cache.
func checkCache(cacheDir string) []DoctorCheck {
	stats, err := cache.GetStatsLite(cacheDir)
	if err != nil {
		return []DoctorCheck{{Check: "cache", Status: DoctorWarning, Result: errorLine(err)}}
	}
	return []DoctorCheck{{Check: "cache", Status: DoctorOK, Result: fmt.Sprintf("%s, %s, %s, %s", stats.Location, cache.FormatBytes(stats.DbSizeBytes), counted(stats.Items, "item", "items"), counted(stats.Repositories, "repository", "repositories"))}}
}

// counted returns a count with its noun.
func counted(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

// checkRemotes reports each registered fork and list member whose remote does not answer, by the facts that the fetches wrote.
func checkRemotes(ws gitmsg.Workspace) []DoctorCheck {
	facts, err := cache.GetNoAnswers()
	if err != nil {
		return []DoctorCheck{{Check: "remotes", Status: DoctorWarning, Result: errorLine(err)}}
	}
	lists := social.GetLists(ws)
	if !lists.Success {
		return []DoctorCheck{{Check: "remotes", Status: DoctorWarning, Result: protocol.TextWithoutUserInformation(lists.Error.Text())}}
	}
	kinds, removals := map[protocol.RepoID][]string{}, map[protocol.RepoID][]string{}
	add := func(id protocol.RepoID, kind, removal, stored string) {
		kinds[id] = append(kinds[id], kind)
		removals[id] = append(removals[id], removal+" "+protocol.WithoutUserInformation(stored))
	}
	for _, id := range ws.Forks {
		add(id, "fork", "gitsocial fork remove", cmp.Or(string(ws.ForkAddresses[id]), string(id)))
	}
	forkCount := len(kinds)
	members := map[protocol.RepoID]bool{}
	for _, list := range lists.Data {
		removal := "gitsocial social list remove " + list.ID
		if list.ID == memo.InheritsListID {
			removal = "gitsocial memo inherit remove"
		}
		for _, member := range list.Repositories {
			id := protocol.ParseRepositoryID(member).Repository
			members[id] = true
			add(id, "list "+list.ID, removal, string(social.MemberAddress(member)))
		}
	}
	var problems []DoctorCheck
	for _, id := range slices.Sorted(maps.Keys(kinds)) {
		fact, ok := facts[id]
		if !ok {
			continue
		}
		problems = append(problems, DoctorCheck{
			Check: "remotes", Subject: string(id), Status: DoctorWarning,
			Result: fmt.Sprintf("no answer since %s, %s, %s: %s", fact.Since.UTC().Format("2006-01-02"), counted(fact.Count, "try", "tries"), strings.Join(kinds[id], ", "), protocol.TextWithoutUserInformation(result.OneLine(fact.Error))),
			Repair: "gitsocial fetch --no-wait asks it again; " + strings.Join(removals[id], "; "),
		})
	}
	if len(problems) > 0 {
		return problems
	}
	return []DoctorCheck{{Check: "remotes", Status: DoctorOK, Result: counted(forkCount, "fork", "forks") + ", " + counted(len(members), "list member", "list members")}}
}

// namesOrNone joins names with a comma, or gives none for no name.
func namesOrNone(names []string) string {
	return cmp.Or(strings.Join(names, ", "), "none")
}

// errorLine returns the text of an error on one line, with no user information of a URL.
func errorLine(err error) string {
	return protocol.TextWithoutUserInformation(result.OneLine(err.Error()))
}
