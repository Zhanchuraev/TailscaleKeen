package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const defaultLinkUsername = "file"

var linkUserPattern = regexp.MustCompile(`^[\p{L}\p{Nd}._@+-]+$`)

func validLinkUsername(name string) bool {
	return len(name) > 0 && len(name) <= 64 && linkUserPattern.MatchString(name)
}

func (c linkConfig) offlineEdit(action string, next publicLink) bool {
	if action == "delivery" {
		return next.Paused
	}
	if action == "recipient" || action == "presentation" || action == "style" {
		return true
	}
	if action != "options" {
		return action == "access"
	}
	if !next.AutoCheck {
		return true
	}
	for _, prior := range c.Links {
		if prior.ID == next.ID {
			return prior.AutoCheck && prior.Limit == next.Limit
		}
	}
	return false
}

// Preserve the on-disk representation and revision of older publications.
// A protected link with no stored username has always used "file".
func (l publicLink) loginName() string {
	if l.Username == "" {
		return defaultLinkUsername
	}
	return l.Username
}

func (l publicLink) challenge() string {
	realm := "File download"
	if l.UploadMiB > 0 {
		realm = "Upload"
	}
	// Each publication is its own HTTP Basic protection space. No password,
	// username, download token, or original management ID in the challenge.
	return `Basic realm="` + realm + " " + policyRevision(M{"link": l.ID})[:16] + `", charset="UTF-8"`
}

func (l *publicLink) setUsername(name string) bool {
	if name != "" && !validLinkUsername(name) {
		return false
	}
	if name == defaultLinkUsername {
		name = ""
	}
	l.Username = name
	return true
}

func (l *publicLink) setCredentials(name, pwd string) bool {
	if len(pwd) < 8 || len(pwd) > 128 || !utf8.ValidString(pwd) || strings.ContainsAny(pwd, "\r\n\x00") || !l.setUsername(name) {
		return false
	}
	l.Password = passwordHash(pwd)
	return true
}

// Never infer removal from an omitted or empty password. The revision
// and confirmation are checked before this patch is applied to a copy.
func (l *publicLink) changeCredentials(patch M) bool {
	name, named := patch["username"].(string)
	switch gs(patch, "mode") {
	case "set":
		return len(patch) == 3 && named && l.setCredentials(name, gs(patch, "password"))
	case "rename":
		return len(patch) == 2 && named && name != "" && l.Password != "" && l.setUsername(name)
	case "remove":
		if len(patch) != 1 || l.Password == "" || l.UploadMiB != 0 || l.Guests != ([extraRecipients]linkRecipient{}) {
			return false
		}
		l.Username, l.Password, l.Style.Alias = "", "", ""
		l.Primary = linkAllowance{}
		return true
	}
	return false
}
