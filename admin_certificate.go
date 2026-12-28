package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// This action belongs to the local router. It does not forward the browser's
// admin token, accept a hostname/path, or return certificate or key material.
var localCertSlot = make(chan struct{}, 1)
var localCertVersion = regexp.MustCompile(`^pair-[0-9]+$`)

func localCertIdentity(snap M) (host, scope string) {
	control := strings.TrimSuffix(gs(gm(snap, "prefs"), "ControlURL"), "/")
	if control != "https://controlplane.tailscale.com" && control != "https://login.tailscale.com" || gs(snap, "backend_state") != "Running" || !gb(snap, "online") {
		return "", ""
	}
	self := gm(snap, "self")
	host = clientDomain(gs(self, "DNSName"))
	if idOf(self) == "" || !strings.HasSuffix(host, ".ts.net") || strings.Count(host, ".") < 3 {
		return "", ""
	}
	for _, name := range strList(snap["cert_domains"]) {
		if clientDomain(name) == host {
			return host, policyRevision(M{"node": idOf(self), "domain": host, "control": control})
		}
	}
	return "", ""
}
func certFolder(dir string) bool {
	st, e := os.Lstat(dir)
	return e == nil && st.IsDir() && st.Mode().Perm()&0077 == 0
}
func certPairInfo(dir, host string) (time.Time, bool) {
	if !certFolder(dir) {
		return time.Time{}, false
	}
	for _, name := range []string{"cert.pem", "key.pem"} {
		st, e := os.Lstat(filepath.Join(dir, name))
		if e != nil || !st.Mode().IsRegular() || st.Size() > 128<<10 || name == "key.pem" && st.Mode().Perm()&0077 != 0 {
			return time.Time{}, false
		}
	}
	pair, e := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if e != nil || len(pair.Certificate) == 0 {
		return time.Time{}, false
	}
	cert, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil || cert.VerifyHostname(host) != nil || cert.NotBefore.After(time.Now()) {
		return time.Time{}, false
	}
	return cert.NotAfter, true
}
func certCurrent(dir, host string) (string, time.Time, error) {
	if _, e := os.Lstat(dir); os.IsNotExist(e) {
		return "", time.Time{}, nil
	}
	if !certFolder(dir) {
		return "", time.Time{}, errAdminInvalid
	}
	base, e := os.Readlink(filepath.Join(dir, "current"))
	if os.IsNotExist(e) {
		return "", time.Time{}, nil
	}
	if e != nil || !localCertVersion.MatchString(base) {
		return "", time.Time{}, errAdminInvalid
	}
	expires, valid := certPairInfo(filepath.Join(dir, base), host)
	if !valid {
		return "", time.Time{}, errAdminInvalid
	}
	return base, expires, nil
}
func (a *App) localCertificate(ctx context.Context, data M, active func() bool) (M, error) {
	issue := gs(data, "action") == "certIssue"
	if (!issue && (gs(data, "action") != "certView" || len(data) != 1)) || (issue && (len(data) != 3 || gs(data, "expect") != "certIssue" || gs(data, "revision") == "")) {
		return nil, E(errAdminRequest.Error())
	}
	select {
	case localCertSlot <- struct{}{}:
		defer func() { <-localCertSlot }()
	default:
		return nil, E(errPolicyBusy.Error(), 429)
	}
	snap, e := a.svc.ts.snapshot(true)
	host, scope := localCertIdentity(snap)
	if e != nil || host == "" {
		return nil, E("Нужен подключённый клиент Tailscale с разрешением HTTPS для имени этого роутера.")
	}
	dir := filepath.Join(a.state, "admin-cert-"+scope[:24])
	old, expires, e := certCurrent(dir, host)
	if e != nil {
		return nil, E(errAdminInvalid.Error())
	}
	view := func(label string, expiry time.Time) M {
		out := M{"domain": host, "revision": policyRevision(M{"scope": scope, "pair": label}), "installed": label != ""}
		if label != "" {
			out["expires"] = policyTime(&expiry)
			out["path"] = filepath.Join(dir, "current")
		}
		return out
	}
	info := view(old, expires)
	if !issue {
		return info, nil
	}
	if info["revision"] != gs(data, "revision") || ctx.Err() != nil || !active() {
		return nil, E(errAdminConflict.Error())
	}
	if e = os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) || !certFolder(dir) {
		return nil, E(errAdminInvalid.Error())
	}
	tmp, e := os.MkdirTemp(dir, "pair-")
	if e != nil {
		return nil, E(errAdminInvalid.Error())
	}
	keep := false
	defer func() {
		if !keep {
			for _, name := range []string{"cert.pem", "key.pem", "next"} {
				_ = os.Remove(filepath.Join(tmp, name))
			}
			_ = os.Remove(tmp)
		}
	}()
	// The daemon may need to contact its issuer. Do not retain profileGate
	// across that wait. Revalidate the profile before exposing the new pair.
	output, e := a.svc.ts.run(18*time.Second, false, "cert", "--min-validity=168h", "--cert-file="+filepath.Join(tmp, "cert.pem"), "--key-file="+filepath.Join(tmp, "key.pem"), host)
	if e != nil || output.Code != 0 {
		return nil, E("Не удалось получить сертификат Tailscale. Проверьте HTTPS и повторите позже.")
	}
	expiry, ok := certPairInfo(tmp, host)
	if !ok || time.Until(expiry) <= 0 || expiry.Before(expires) {
		return nil, E(errAdminInvalid.Error())
	}
	if !a.svc.profileGate.TryRLock() {
		return nil, E(errAdminConflict.Error())
	}
	defer a.svc.profileGate.RUnlock()
	last, e := a.svc.ts.snapshot(true)
	_, actual := localCertIdentity(last)
	if e != nil || actual != scope || ctx.Err() != nil || !active() {
		return nil, E(errAdminConflict.Error())
	}
	label := filepath.Base(tmp)
	next := filepath.Join(tmp, "next")
	if !localCertVersion.MatchString(label) || os.Symlink(label, next) != nil || os.Rename(next, filepath.Join(dir, "current")) != nil {
		return nil, E(errAdminInvalid.Error())
	}
	keep = true
	if old != "" {
		for _, name := range []string{"cert.pem", "key.pem"} {
			_ = os.Remove(filepath.Join(dir, old, name))
		}
		_ = os.Remove(filepath.Join(dir, old))
	}
	return view(label, expiry), nil
}
