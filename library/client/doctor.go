// doctor.go - The checks of the setup of a workspace: each reads one fact and reports it, and none repairs it
package client

import (
	"cmp"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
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

// namesOrNone joins names with a comma, or gives none for no name.
func namesOrNone(names []string) string {
	return cmp.Or(strings.Join(names, ", "), "none")
}

// errorLine returns the text of an error on one line, with no user information of a URL.
func errorLine(err error) string {
	return protocol.TextWithoutUserInformation(result.OneLine(err.Error()))
}
