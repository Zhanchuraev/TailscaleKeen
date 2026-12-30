package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Neither the browser nor an API response can supply an endpoint or HTTP verb.
// The authenticated handler validates the configured origin and pins its dialer.
type adminRequest struct {
	WarningDays   int                 `json:"warningDays"`
	CareSelection map[string][]string `json:"careSelection"`
	CareSubnets   bool                `json:"careSubnets"`
	CareRoutes    []string            `json:"careRoutes"`
	CareNodes     []string            `json:"careNodes"`
	ReplacementID string              `json:"replacementId"`
	RotationProof string              `json:"rotationProof"`
	CareWeeks     int                 `json:"careWeeks"`
	CareConsent   bool                `json:"careConsent"`
	IncludeIPv6   bool                `json:"includeIPv6"`
	Days          int                 `json:"days"`
	Stream        *adminLogTarget     `json:"stream"`

	Endpoint                 string             `json:"endpoint"`
	Events                   []string           `json:"events"`
	Slot                     int                `json:"slot"`
	Changes                  []adminBatchChange `json:"changes"`
	Minutes                  int                `json:"minutes"`
	StartAt                  int64              `json:"startAt"`
	FromRoom                 int                `json:"fromRoom"`
	ToRoom                   int                `json:"toRoom"`
	Ephemeral                bool               `json:"ephemeral"`
	Pair                     *adminPeerPair     `json:"pair"`
	ClientTime               int64              `json:"clientTime"`
	ownerName, ownerRevision string
	careIdentity             string
	Policy                   string `json:"policy"`
	Ticket                   string `json:"ticket"`
	policyCtx                adminPolicyContext
	sessionValid             func() bool
	Provider                 string   `json:"provider"`
	Server                   string   `json:"server"`
	Token                    string   `json:"token"`
	Action                   string   `json:"action"`
	ID                       string   `json:"id"`
	Revision                 string   `json:"revision"`
	Name                     string   `json:"name"`
	PreviousName             string   `json:"previousName"`
	Approved                 []string `json:"approved"`
	Previous                 []string `json:"previous"`
	Authorized               *bool    `json:"authorized"`
	AuthID                   string   `json:"authId"`
	UserID                   string   `json:"userId"`
	Email                    *string  `json:"email"`
	DisplayName              *string  `json:"displayName"`
	PreviousEmail            *string  `json:"previousEmail"`
	PreviousDisplayName      *string  `json:"previousDisplayName"`
	Expect                   string   `json:"expect"`
	Tags                     []string `json:"tags"`
	PreviousTags             []string `json:"previousTags"`
}

// Only these fields may be returned to the browser. Do not proxy raw device
// objects: both APIs include key material and internal connectivity details.
type adminDevice struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Hostname          string   `json:"hostname"`
	User              string   `json:"user"`
	UserID            string   `json:"userId,omitempty"`
	IPs               []string `json:"ips"`
	Online            bool     `json:"online"`
	LastSeen          string   `json:"lastSeen"`
	Created           string   `json:"created"`
	Expiry            string   `json:"expiry"`
	CanRenew          bool     `json:"canRenew,omitempty"`
	RenewCheck        bool     `json:"renewCheck,omitempty"`
	Expired           bool     `json:"expired,omitempty"`
	OverlapApprovals  []int    `json:"overlapApprovals,omitempty"`
	Tags              []string `json:"tags"`
	Authorized        *bool    `json:"authorized,omitempty"`
	Revision          string   `json:"revision,omitempty"`
	RoutesUnavailable bool     `json:"routesUnavailable,omitempty"`
	adminRoutes
}

type adminRoutes struct {
	Advertised []string `json:"advertised"`
	Approved   []string `json:"approved"`
}

type adminUser struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Provider    string `json:"provider"`
	DeviceCount int    `json:"deviceCount"`
	Role        string `json:"role,omitempty"`
}

type adminOverview struct {
	Devices []adminDevice `json:"devices"`
	Users   []adminUser   `json:"users"`
	Warning string        `json:"warning,omitempty"`
}

type adminDirectoryUser struct {
	adminUser
	Login     string                `json:"loginName"`
	NodeCount *int                  `json:"nodeCount"`
	Nodes     []struct{ ID string } `json:"nodes"`
}

func (u adminDirectoryUser) public(cloud bool) adminUser {
	if cloud {
		u.Provider = "tailscale"
	} else if u.NodeCount != nil {
		u.DeviceCount = *u.NodeCount
	}
	if u.Name == "" {
		u.Name = u.Login
	}
	if cloud && u.Email == "" && strings.Contains(u.Login, "@") {
		u.Email = u.Login
	}
	return u.adminUser
}

type adminRouteFields struct {
	Advertised []string `json:"advertisedRoutes"`
	Enabled    []string `json:"enabledRoutes"`
}

func (r adminRouteFields) public() adminRoutes {
	return adminRoutes{append([]string{}, r.Advertised...), append([]string{}, r.Enabled...)}
}

// Headscale /api/headscale/v0 and Tailscale /api/v2 share the route fields.
// Headscale v0 name is the editable label. hostname remains device-reported.
type adminNode struct {
	ID, NodeID, Name, Hostname, User, OS         string
	LastSeen, Created, Expiry, Expires, Revision string
	ConnectedToControl, KeyExpiryDisabled        bool
	Expired                                      bool
	Authorized, Approved                         *bool
	Tags, Addresses                              []string
	Owner                                        struct {
		User adminDirectoryUser
		Tags []string
	}
	adminRouteFields
}

func (n adminNode) public(cloud bool) adminDevice {
	d := adminDevice{ID: n.ID, Name: n.Name, Hostname: n.Hostname, Online: n.ConnectedToControl,
		IPs: append([]string{}, n.Addresses...), LastSeen: n.LastSeen, Created: n.Created,
		adminRoutes:       n.adminRouteFields.public(),
		RoutesUnavailable: n.Advertised == nil || n.Enabled == nil}
	if cloud {
		if n.NodeID != "" {
			d.ID = n.NodeID
		}
		d.Name, _, _ = strings.Cut(n.Name, ".")
		d.User, d.Authorized = n.User, n.Authorized
		if !n.KeyExpiryDisabled {
			d.Expiry = n.Expires
			// A plan is bound to the stable ID and exact advertised tags.
			// Unsupported clients must not get a reauthentication recipe.
			end, err := time.Parse(time.RFC3339, n.Expires)
			d.CanRenew = strings.EqualFold(n.OS, "linux") && !n.Expired && adminCloudID.MatchString(n.NodeID) && n.Authorized != nil && *n.Authorized &&
				len(n.Tags) > 0 && len(n.Tags) <= 32 && len(n.Advertised) == 0 && err == nil && end.After(time.Now())
			for _, tag := range n.Tags {
				if !adminTagName.MatchString(tag) {
					d.CanRenew = false
					break
				}
			}
			// Device listings can omit routes. Offer a preflight only and
			// require the device to read its own live preferences in either case.
			if d.CanRenew && n.Advertised == nil {
				d.CanRenew, d.RenewCheck = false, true
			}
		}
		d.Tags = append([]string{}, n.Tags...)
	} else {
		d.User, d.UserID = n.Owner.User.public(false).Name, n.Owner.User.ID
		d.Authorized, d.Expiry, d.Revision = n.Approved, n.Expiry, n.Revision
		d.Expired = n.Expired
		d.Tags = append([]string{}, n.Owner.Tags...)
	}
	return d
}

// Headscale v0 matches approved routes by exact prefix. Flag unmatched
// approvals that cover or sit inside an advertised network for review.
// Neither side of the Exit Node pair should match ordinary subnets.
func (d adminDevice) overlapApprovals() []int {
	if d.RoutesUnavailable || len(d.Advertised) == 0 || len(d.Approved) == 0 {
		return nil
	}
	announced := make([]netip.Prefix, 0, len(d.Advertised))
	exact := make(map[string]bool, len(d.Advertised))
	for _, s := range d.Advertised {
		if p, err := netip.ParsePrefix(s); err == nil && p.Bits() > 0 {
			announced = append(announced, p.Masked())
			exact[s] = true
		}
	}
	overlaps := routeOverlapCheck(announced)
	var indices []int
	for i, s := range d.Approved {
		if exact[s] {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil && p.Bits() > 0 && overlaps(p) {
			indices = append(indices, i)
		}
	}
	return indices
}

const (
	adminMaxRows  = 4096
	adminMaxBytes = 8 << 20
)

var (
	adminCloudID     = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	adminDeviceName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	adminAuthID      = regexp.MustCompile(`^hskey-authreq-[a-zA-Z0-9_-]{1,50}$`)
	errAdminNotFound = errors.New("Объект или метод API не найден. Проверьте адрес, версию сервера и актуальность запроса.")
	errAdminRequest  = errors.New("Проверьте параметры операции.")
	errAdminInvalid  = errors.New("Не удалось прочитать ответ API. Проверьте адрес сервера и версию API.")
	errAdminConflict = errors.New("Данные изменились. Обновите список и проверьте выбор.")
	errAdminSize     = errors.New("Слишком большой ответ API. Данные не применены.")
	errAdminUnknown  = errors.New("Результат операции неизвестен. Обновите список перед повторной попыткой.")
)

func adminNumericID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == id
}

type adminAPI struct {
	aclETag      string
	ctx          context.Context
	client       *http.Client
	base, token  string
	cloud        bool
	remaining    int64
	sessionValid func() bool
	requireClock bool
}

func validAdminToken(token string) bool {
	return token != "" && len(token) <= 4096 && strings.IndexFunc(token, func(x rune) bool { return x < 33 || x > 126 }) < 0
}

// Each list page, validation and write is a new privileged operation. A
// password reset must also invalidate follow-up requests in a running job.
func (a *adminAPI) do(req *http.Request) (*http.Response, error) {
	if req.Context().Err() != nil || (a.sessionValid != nil && !a.sessionValid()) {
		return nil, context.Canceled
	}
	return a.client.Do(req)
}

func adminProvider(ctx context.Context, client *http.Client, req adminRequest) (any, error) {
	u, err := url.Parse(req.Server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || req.Server != "https://"+u.Host ||
		client == nil || !validAdminToken(req.Token) {
		return nil, errAdminRequest
	}
	// Refuse even same-origin redirects. Data-changing calls must not silently
	// turn into GETs, or be replayed against other URLs.
	httpClient := *client
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	httpClient.Jar = nil
	a := adminAPI{ctx: ctx, client: &httpClient, token: req.Token, remaining: adminMaxBytes, sessionValid: req.sessionValid}
	switch req.Provider {
	case "headscale":
		a.base = req.Server + "/api/headscale/v0"
	case "tailscale":
		if req.Server != "https://api.tailscale.com" {
			return nil, errAdminRequest
		}
		a.base = req.Server + "/api/v2"
		a.cloud = true
	default:
		return nil, errAdminRequest
	}
	switch req.Action {
	case "keyAuditPreview", "keyAuditEnable", "archivePreview", "archiveEnable", "archiveRead", "archivePause", "archiveResume", "archiveErase", "keyExpiry", "batchPreview", "batchCommit", "batchHistory", "batchUndoPreview", "batchUndo",
		"careView", "carePreview", "careEnable", "careStop", "careRestore", "careDiscard", "roomPreview", "roomSchedule", "peerPreview", "peerSchedule", "invite", "inviteRevoke":
		if a.cloud || req.ownerName == "" || req.ownerRevision == "" || req.policyCtx.runtime == nil || req.policyCtx.state == "" {
			return nil, errAdminRequest
		}
		if req.Action == "invite" || req.Action == "inviteRevoke" {
			return a.invitation(req)
		}
		if req.Action == "keyExpiry" {
			return a.keyExpiry(time.Now().UTC())
		}
		if strings.HasPrefix(req.Action, "batch") {
			return a.batch(req, time.Now().UTC())
		}
		return a.care(req, time.Now().UTC())
	case "memberView", "memberRole", "memberSuspend", "memberRestore", "memberApprove",
		"authKeys", "authDetails", "authIssue", "authRevoke", "shareList", "shareInvite", "shareCancel", "memberInvites", "memberInvite", "memberCancel", "postureView", "streamView", "streamSet", "streamStop":
		if !a.cloud || req.ownerName == "" || req.ownerRevision == "" || req.policyCtx.runtime == nil || req.policyCtx.session == "" {
			return nil, errAdminRequest
		}
		return a.tenantTools(req)
	case "cloudRead", "cloudBackup", "cloudCheck", "cloudApply", "cloudAudit", "cloudTraffic", "cloudStatus", "cloudHooks", "cloudCreate", "cloudDelete", "cloudTest", "cloudUpdate":
		if !a.cloud || req.ownerName == "" || req.ownerRevision == "" || req.policyCtx.runtime == nil || req.policyCtx.session == "" {
			return nil, errAdminRequest
		}
		if action := map[string]string{"cloudRead": "getPolicy", "cloudBackup": "getPolicyBackup", "cloudCheck": "checkPolicy", "cloudApply": "applyPolicy"}[req.Action]; action != "" {
			req.Action = action
			return a.policyRequest(req)
		}
		return a.cloudTools(req)
	case "getPolicy", "getPolicyBackup", "checkPolicy", "applyPolicy":
		if a.cloud {
			return nil, errAdminRequest
		}
		return a.policyRequest(req)
	case "list":
		return a.overview()
	case "getRoutes":
		if !a.cloud || !adminCloudID.MatchString(req.ID) {
			return nil, errAdminRequest
		}
		return a.cloudRoutes(req.ID)
	case "createUser":
		if a.cloud || !adminValidUsername(req.Name) {
			return nil, errAdminRequest
		}
		err = a.call(http.MethodPost, "/users", map[string]string{"name": req.Name}, "", nil)
	case "updateUser", "reviewUserDelete", "deleteUser":
		return a.userChange(req)
	case "register":
		if a.cloud || !adminNumericID(req.UserID) || !adminAuthID.MatchString(req.AuthID) {
			return nil, errAdminRequest
		}
		err = a.call(http.MethodPost, "/auth-requests/"+req.AuthID+"/register", map[string]string{"userId": req.UserID}, "", nil)
	case "routes", "revokeUnused", "rename", "delete", "authorize", "expire", "tags":
		err = a.update(req)
	default:
		return nil, errAdminRequest
	}
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// Never expose upstream bodies, Location headers, or url.Error (request URLs
// can contain a registration ID). Bound the combined size across all pages.
func (a *adminAPI) call(method, path string, payload any, revision string, output any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return errAdminRequest
		}
		body = bytes.NewReader(data)
	}
	r, err := http.NewRequestWithContext(a.ctx, method, a.base+path, body)
	if err != nil {
		return errAdminRequest
	}
	r.Header.Set("Authorization", "Bearer "+a.token)
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if revision != "" {
		if len(revision) > 256 || strings.IndexFunc(revision, func(x rune) bool { return x < 33 || x > 126 || x == '"' || x == '\\' }) >= 0 {
			return errAdminInvalid
		}
		r.Header.Set("If-Match", `"`+revision+`"`)
	}
	res, err := a.do(r)
	if err != nil {
		if method != http.MethodGet {
			return errAdminUnknown
		}
		return errors.New("Не удалось подключиться к API. Проверьте адрес, DNS и сертификат сервера.")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
	case http.StatusUnauthorized:
		return errors.New("Токен недействителен или срок его действия истёк.")
	case http.StatusForbidden:
		return errors.New("У токена недостаточно прав для этой операции.")
	case http.StatusConflict, http.StatusPreconditionFailed:
		return errAdminConflict
	case http.StatusNotFound:
		return errAdminNotFound
	case http.StatusTooManyRequests:
		return errors.New("Сервер ограничил число запросов. Повторите позже.")
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return errors.New("Сервер отклонил параметры операции. Проверьте введённые данные.")
	default:
		if method != http.MethodGet && res.StatusCode >= 500 {
			return errAdminUnknown
		}
		return errors.New("Запрос к API не выполнен. Код HTTP " + strconv.Itoa(res.StatusCode) + ".")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, a.remaining+1))
	a.remaining -= int64(len(data))
	if err != nil || a.remaining < 0 {
		if method != http.MethodGet {
			return errAdminUnknown
		}
		if err != nil {
			return errAdminInvalid
		}
		return errAdminSize
	}
	if output == nil {
		if len(bytes.TrimSpace(data)) > 0 && !json.Valid(data) {
			return errAdminUnknown
		}
		return nil
	}
	if json.Unmarshal(data, output) != nil {
		return errAdminInvalid
	}
	// A gateway may unexpectedly echo the Authorization value in a reply.
	// Only inspect the decoded fields retained by our provider.
	if len(a.token) >= 16 {
		fields, err := json.Marshal(output)
		defer clear(fields)
		// Compare serialized values on both sides, including JSON's HTML escapes.
		quoted, _ := json.Marshal(a.token)
		defer clear(quoted)
		if err != nil || bytes.Contains(fields, quoted[1:len(quoted)-1]) {
			return errAdminInvalid
		}
	}
	return nil
}

func (a *adminAPI) overview() (adminOverview, error) {
	o := adminOverview{Devices: []adminDevice{}, Users: []adminUser{}}
	ids := map[string]bool{}
	err := a.pages(false, func(page adminPage) error {
		rows := page.Nodes
		if a.cloud {
			rows = page.Devices
		}
		if rows == nil {
			return errAdminInvalid
		}
		if len(o.Devices)+len(rows) > adminMaxRows {
			return errAdminSize
		}
		for _, n := range rows {
			d := n.public(a.cloud)
			if !a.cloud {
				d.OverlapApprovals = d.overlapApprovals()
			}
			if ids[d.ID] || !a.validID(d.ID) {
				return errAdminInvalid
			}
			ids[d.ID] = true
			o.Devices = append(o.Devices, d)
		}
		return nil
	})
	if err != nil {
		return adminOverview{}, err
	}
	// An OAuth client may be entitled to read devices only. Never return a
	// partial list of users, particularly when selecting a registration owner.
	err = a.pages(true, func(page adminPage) error {
		if page.Users == nil {
			return errAdminInvalid
		}
		if len(o.Users)+len(page.Users) > adminMaxRows {
			return errAdminSize
		}
		for _, u := range page.Users {
			if !a.validID(u.ID) {
				return errAdminInvalid
			}
			o.Users = append(o.Users, u.public(a.cloud))
		}
		return nil
	})
	if err != nil {
		o.Users = []adminUser{}
		o.Warning = "Список пользователей недоступен. " + err.Error()
	}
	return o, nil
}

type adminPage struct {
	Devices       []adminNode
	Nodes         []adminNode
	Users         []adminDirectoryUser
	NextPageToken string
}

func (a *adminAPI) pages(users bool, visit func(adminPage) error) error {
	path := "/nodes?pageSize=200"
	if users {
		path = "/users?pageSize=200"
	}
	if a.cloud {
		path = "/tailnet/-/devices?fields=all"
		if users {
			path = "/tailnet/-/users"
		}
	}
	seen := map[string]bool{}
	for suffix := ""; ; {
		var page adminPage
		if err := a.call(http.MethodGet, path+suffix, nil, "", &page); err != nil {
			return err
		}
		if err := visit(page); err != nil {
			return err
		}
		token := page.NextPageToken
		if token == "" {
			return nil
		}
		if a.cloud || seen[token] || len(token) > 4096 || len(seen) >= 32 {
			return errAdminInvalid
		}
		seen[token] = true
		suffix = "&pageToken=" + url.QueryEscape(token)
	}
}

func (a *adminAPI) validID(id string) bool {
	if a.cloud {
		return adminCloudID.MatchString(id)
	}
	return adminNumericID(id)
}

func (a *adminAPI) cloudRoutes(id string) (adminRoutes, error) {
	var r adminRouteFields
	if err := a.call(http.MethodGet, "/device/"+id+"/routes", nil, "", &r); err != nil {
		return adminRoutes{}, err
	}
	if r.Advertised == nil || r.Enabled == nil {
		return adminRoutes{}, errAdminInvalid
	}
	return r.public(), nil
}

func (a *adminAPI) update(req adminRequest) error {
	if !a.validID(req.ID) || (a.cloud && req.Action == "revokeUnused") {
		return errAdminRequest
	}
	path, query := "/nodes/"+req.ID, ""
	if a.cloud {
		path, query = "/device/"+req.ID, "?fields=all"
	}
	var n adminNode
	if err := a.call(http.MethodGet, path+query, nil, "", &n); err != nil {
		return err
	}
	d := n.public(a.cloud)
	if d.ID != req.ID || (!a.cloud && (d.Revision == "" || d.Revision != req.Revision)) {
		return errAdminConflict
	}
	// A Headscale revision does not cover session status or IP changes.
	// Recheck these too on the final read before a scheduled write or undo.
	if req.careIdentity != "" && (careIdentity(d) != req.careIdentity || !d.Online || d.Authorized == nil || !*d.Authorized || d.Expired) {
		return errAdminConflict
	}
	if req.Action != "routes" && d.Name != req.PreviousName {
		return errAdminConflict
	}
	switch req.Action {
	case "expire":
		if d.Name == "" {
			return errAdminRequest
		}
		return a.call(http.MethodPost, path+"/expire", nil, d.Revision, nil)
	case "tags":
		// Moving a user-owned machine to a tagged identity cannot be
		// reversed via this API. Only edit existing tagged identities.
		if d.Name == "" || len(d.Tags) == 0 || d.UserID != "" || len(req.Tags) == 0 || len(req.Tags) > 256 {
			return errAdminRequest
		}
		if !slices.Equal(sortedAdminRoutes(d.Tags), sortedAdminRoutes(req.PreviousTags)) {
			return errAdminConflict
		}
		seen := map[string]bool{}
		for _, tag := range req.Tags {
			if seen[tag] || !adminTagName.MatchString(tag) {
				return errAdminRequest
			}
			seen[tag] = true
		}
		method := http.MethodPut
		if a.cloud {
			method = http.MethodPost
		}
		return a.call(method, path+"/tags", map[string][]string{"tags": req.Tags}, d.Revision, nil)
	case "delete":
		if d.Name == "" {
			return errAdminRequest
		}
		return a.call(http.MethodDelete, path, nil, d.Revision, nil)
	case "rename":
		if !adminDeviceName.MatchString(req.Name) {
			return errors.New("Для имени устройства используйте до 63 строчных латинских букв, цифр и дефисов. Дефис допускается только внутри имени.")
		}
		body := map[string]string{"name": req.Name}
		if a.cloud {
			return a.call(http.MethodPost, path+"/name", body, "", nil)
		}
		return a.call(http.MethodPatch, path, body, d.Revision, nil)
	case "authorize":
		if req.Authorized == nil || d.Authorized == nil {
			return errAdminRequest
		}
		if *d.Authorized == *req.Authorized {
			return nil
		}
		if a.cloud {
			return a.call(http.MethodPost, path+"/authorized", map[string]bool{"authorized": *req.Authorized}, "", nil)
		}
		return a.call(http.MethodPut, path+"/approval", map[string]bool{"approved": *req.Authorized}, d.Revision, nil)
	case "routes", "revokeUnused":
		routes := d.adminRoutes
		method := http.MethodPut
		if a.cloud {
			var err error
			routes, err = a.cloudRoutes(req.ID)
			if err != nil {
				return err
			}
			method = http.MethodPost
		} else if d.RoutesUnavailable {
			return errAdminInvalid
		}
		if err := routes.check(req); err != nil {
			return err
		}
		if req.Action == "revokeUnused" {
			if err := d.validatePrune(req.Approved); err != nil {
				return err
			}
			if err := a.call(method, path+"/routes", map[string][]string{"routes": req.Approved}, d.Revision, nil); err != nil {
				return err
			}
			var check adminNode
			if err := a.call(http.MethodGet, path, nil, "", &check); err != nil {
				return errAdminUnknown
			}
			after := check.public(false)
			if after.ID != d.ID || after.RoutesUnavailable || !slices.Equal(sortedAdminRoutes(after.Approved), sortedAdminRoutes(req.Approved)) {
				return errAdminUnknown
			}
			return nil
		}
		return a.call(method, path+"/routes", map[string][]string{"routes": req.Approved}, d.Revision, nil)
	}
	return errAdminRequest
}

// A route update is a full replacement. Allow retaining existing approvals
// after an advertisement is withdrawn, but never enable a new unoffered route.
func (r adminRoutes) check(req adminRequest) error {
	if req.Approved == nil || req.Previous == nil {
		return errAdminRequest
	}
	if !slices.Equal(sortedAdminRoutes(r.Approved), sortedAdminRoutes(req.Previous)) {
		return errAdminConflict
	}
	allowed := map[string]bool{}
	for _, s := range r.Approved {
		allowed[s] = true
	}
	for _, s := range r.Advertised {
		allowed[s] = true
	}
	chosen := map[string]bool{}
	for _, s := range req.Approved {
		p, err := netip.ParsePrefix(s)
		if err != nil || p.Masked() != p || chosen[s] || !allowed[s] {
			return errors.New("Список маршрутов изменился или содержит недоступную сеть. Обновите список.")
		}
		chosen[s] = true
	}
	if chosen["0.0.0.0/0"] != chosen["::/0"] {
		return errors.New("Для Exit Node выберите оба маршрута по умолчанию или отключите оба.")
	}
	return nil
}

// Recompute eligibility from the fresh server snapshot, never the browser.
func (d adminDevice) validatePrune(keep []string) error {
	if d.RoutesUnavailable || keep == nil || len(keep) >= len(d.Approved) {
		return errAdminRequest
	}
	protected := make(map[string]bool)
	for _, s := range d.Advertised {
		p, err := netip.ParsePrefix(s)
		if err != nil || p != p.Masked() || p.String() != s {
			return errAdminInvalid
		}
		protected[s] = true
	}
	for _, i := range d.overlapApprovals() {
		protected[d.Approved[i]] = true
	}
	left := make(map[string]bool, len(keep))
	for _, s := range keep {
		left[s] = true
	}
	for _, s := range d.Approved {
		p, err := netip.ParsePrefix(s)
		if err != nil || p != p.Masked() || p.String() != s {
			return errAdminInvalid
		}
		if !left[s] && (p.Bits() == 0 || protected[s]) {
			return errAdminConflict
		}
		delete(left, s)
	}
	if len(left) != 0 {
		return errAdminRequest
	}
	return nil
}

func sortedAdminRoutes(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}
