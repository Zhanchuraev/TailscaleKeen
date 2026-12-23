package main

import (
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	adminTagName        = regexp.MustCompile(`^tag:[a-z][a-z0-9-]{0,62}$`)
	adminUserName       = regexp.MustCompile(`^[\pL0-9][\pL\p{Nd}_.@-]{1,253}$`)
	adminDeleteExpect   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	errAdminUserDevices = errors.New("За пользователем закреплены устройства. Панель не удаляет их вместе с учётной записью.")
	errAdminUserKeys    = errors.New("У пользователя есть ключи API или регистрации. Учитываются также отозванные и истёкшие ключи. Удаление отменено.")
	errAdminLastUser    = errors.New("Последнего пользователя удалить нельзя.")
)

func adminValidUsername(name string) bool {
	return adminUserName.MatchString(name) && strings.Count(name, "@") <= 1
}

func adminUserText(s string, maxLen int) bool {
	return utf8.RuneCountInString(s) <= maxLen && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
	}) < 0
}

// Headscale v0 does not implement If-Match for users. Compare the displayed
// values on a fresh GET and only PATCH fields that the operator edited.
func (a *adminAPI) editUser(path string, u adminDirectoryUser, req adminRequest) error {
	if req.Email == nil || req.DisplayName == nil || req.PreviousEmail == nil || req.PreviousDisplayName == nil {
		return errAdminRequest
	}
	if *req.PreviousEmail != u.Email || *req.PreviousDisplayName != u.DisplayName {
		return errAdminConflict
	}
	patch := map[string]string{}
	if req.Name != u.Name {
		if !adminValidUsername(req.Name) {
			return errAdminRequest
		}
		patch["name"] = req.Name
	}
	if email := *req.Email; email != u.Email {
		if email != "" {
			parsed, err := mail.ParseAddress(email)
			if err != nil || parsed.Name != "" || parsed.Address != email || !adminUserText(email, 254) {
				return errors.New("Введите один адрес электронной почты без имени.")
			}
		}
		patch["email"] = email
	}
	if name := *req.DisplayName; name != u.DisplayName {
		if !adminUserText(name, 128) {
			return errAdminRequest
		}
		patch["displayName"] = name
	}
	if len(patch) == 0 {
		return errAdminRequest
	}
	var result adminDirectoryUser
	if err := a.call(http.MethodPatch, path, patch, "", &result); err != nil {
		return err
	}
	if result.ID != u.ID || result.Name != req.Name || result.Email != *req.Email || result.DisplayName != *req.DisplayName {
		return errAdminUnknown
	}
	return nil
}

type adminDeleteReview struct {
	Expect       string `json:"expect"`
	AuthKeyCount int    `json:"authKeyCount"`
	APIKeyCount  int    `json:"apiKeyCount"`
	DeviceCount  int    `json:"deviceCount"`
}

type adminUserDeletion struct {
	Expect       string
	Nodes        []struct{ ID string }
	AuthKeyCount *int
	APIKeyCount  *int
}

func (a *adminAPI) userChange(req adminRequest) (any, error) {
	// Tailscale v2 does not offer a conditional, non-cascading delete with
	// a preview of the affected keys and devices.
	if a.cloud || !adminNumericID(req.UserID) || req.PreviousName == "" {
		return nil, errAdminRequest
	}
	if req.Action == "deleteUser" && !adminDeleteExpect.MatchString(req.Expect) {
		return nil, errAdminRequest
	}
	path := "/users/" + req.UserID
	var u adminDirectoryUser
	if err := a.call(http.MethodGet, path, nil, "", &u); err != nil {
		return nil, err
	}
	if u.ID != req.UserID || u.Name != req.PreviousName {
		return nil, errAdminConflict
	}
	if u.Provider != "local" {
		return nil, errors.New("Изменить можно только локальную учётную запись Headscale.")
	}
	ok := map[string]bool{"ok": true}
	if req.Action == "updateUser" {
		if err := a.editUser(path, u, req); err != nil {
			return nil, err
		}
		return ok, nil
	}
	if req.Action != "reviewUserDelete" && req.Action != "deleteUser" {
		return nil, errAdminRequest
	}
	if u.NodeCount == nil || u.Nodes == nil {
		return nil, errAdminInvalid
	}
	if *u.NodeCount != 0 || len(u.Nodes) != 0 {
		return nil, errAdminUserDevices
	}

	// Also ensure query parameters survive the reverse proxy before sending
	// DELETE with dryRun=true. Never request withNodes, even in a dry run.
	var first adminPage
	if err := a.call(http.MethodGet, "/users?pageSize=1", nil, "", &first); err != nil {
		return nil, err
	}
	if len(first.Users) != 1 || !adminNumericID(first.Users[0].ID) {
		return nil, errAdminInvalid
	}
	if first.NextPageToken == "" {
		return nil, errAdminLastUser
	}
	var del adminUserDeletion
	if err := a.call(http.MethodDelete, path+"?dryRun=true", nil, "", &del); err != nil {
		return nil, err
	}
	if !adminDeleteExpect.MatchString(del.Expect) || del.Nodes == nil || del.AuthKeyCount == nil || del.APIKeyCount == nil ||
		*del.AuthKeyCount < 0 || *del.APIKeyCount < 0 {
		return nil, errAdminInvalid
	}
	if len(del.Nodes) != 0 {
		return nil, errAdminUserDevices
	}
	// Counts include expired/revoked keys and any key belonging to the caller.
	// Do not return an actionable expect token if anything would be cascaded.
	review := adminDeleteReview{AuthKeyCount: *del.AuthKeyCount, APIKeyCount: *del.APIKeyCount}
	if review.AuthKeyCount == 0 && review.APIKeyCount == 0 {
		review.Expect = del.Expect
	}
	if req.Action == "reviewUserDelete" {
		return review, nil
	}
	if review.Expect == "" {
		return nil, errAdminUserKeys
	}
	if req.Expect != review.Expect {
		return nil, errAdminConflict
	}

	// Headscale checks expect in the deletion transaction against the user
	// identity and all device and key IDs. A concurrent new key blocks deletion.
	var result adminUserDeletion
	if err := a.call(http.MethodDelete, path+"?expect="+del.Expect, nil, "", &result); err != nil {
		return nil, err
	}
	if result.Expect != del.Expect || result.Nodes == nil || len(result.Nodes) != 0 ||
		result.AuthKeyCount == nil || *result.AuthKeyCount != 0 || result.APIKeyCount == nil || *result.APIKeyCount != 0 {
		return nil, errAdminUnknown
	}
	return ok, nil
}
