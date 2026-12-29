package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Successful authentication events only. Never persist addresses, attempted
// names, HTTP requests or the serialized SFTPGO_LOGIND_USER environment.
const (
	cloudLoginLog     = "/opt/var/lib/usbcloud/logins.tsv"
	cloudHistoryLimit = 256
	cloudHistorySize  = 24 << 10
)

type cloudAccessEvent struct {
	At        int64  `json:"at"`
	Protocol  string `json:"protocol"`
	Remote    string `json:"remote,omitempty"`
	Transfers int    `json:"transfers,omitempty"`
}

func validCloudProtocol(p string) bool {
	return p == "DAV" || p == "HTTP" || p == "OIDC" || p == "SFTP" || p == "SSH" || p == "FTP"
}
func recordCloudLogin() {
	if os.Geteuid() != cloudAccountID || os.Getenv("SFTPGO_LOGIND_STATUS") != "1" {
		return
	}
	name := os.Getenv("SFTPGO_LOGIND_USERNAME")
	proto := os.Getenv("SFTPGO_LOGIND_PROTOCOL")
	if cloudAccountName.MatchString(name) && validCloudProtocol(proto) {
		saveCloudLogin(cloudLoginLog, cloudAccountID, name, proto, time.Now().Unix())
	}
}
func openLoginLog(path string, uid uint32, write bool) (*os.File, error) {
	flag, lock := os.O_RDONLY, syscall.LOCK_SH
	if write {
		flag, lock = os.O_RDWR|os.O_CREATE, syscall.LOCK_EX
	}
	f, e := os.OpenFile(path, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return nil, e
	}
	var st syscall.Stat_t
	if syscall.Fstat(int(f.Fd()), &st) != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Uid != uid || st.Nlink != 1 || st.Mode&0777 != 0600 || syscall.Flock(int(f.Fd()), lock|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}

func saveCloudLogin(path string, uid uint32, name, proto string, ts int64) {
	if !cloudAccountName.MatchString(name) || !validCloudProtocol(proto) || ts <= 0 {
		return
	}
	f, e := openLoginLog(path, uid, true)
	if e != nil {
		return
	}
	defer f.Close()
	size, e := f.Seek(0, io.SeekEnd)
	if e != nil {
		return
	}
	line := strconv.FormatInt(ts, 10) + "\t" + name + "\t" + proto + "\n"
	if size+int64(len(line)) > cloudHistorySize {
		if _, e = f.Seek(-cloudHistorySize/2, io.SeekEnd); e != nil {
			return
		}
		raw, e := io.ReadAll(io.LimitReader(f, cloudHistorySize))
		if e != nil {
			return
		}
		_, entries, _ := strings.Cut(string(raw), "\n")
		if _, e = f.Seek(0, io.SeekStart); e != nil || f.Truncate(0) != nil {
			return
		}
		line = entries + line
	}
	_, _ = f.WriteString(line)
}
func readCloudHistory(path string, uid uint32, byName map[string]*homeCloudUser) {
	f, e := openLoginLog(path, uid, false)
	if e != nil {
		return
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, cloudHistorySize+1))
	if e != nil || len(raw) > cloudHistorySize {
		return
	}
	for _, u := range byName {
		u.History = true
	}
	lines := strings.Split(string(raw), "\n")
	added := 0
	for i := len(lines) - 1; i >= 0 && added < cloudHistoryLimit; i-- {
		p := strings.Split(lines[i], "\t")
		if len(p) != 3 || !validCloudProtocol(p[2]) {
			continue
		}
		u := byName[p[1]]
		at, e := strconv.ParseInt(p[0], 10, 64)
		if u == nil || e != nil || at <= 0 || at > time.Now().Unix()+60 || len(u.Recent) >= 32 || at*1000+999 < u.createdAt {
			continue
		}
		u.Recent = append(u.Recent, cloudAccessEvent{At: at * 1000, Protocol: p[2]})
		added++
	}
}

func (a *cloudUserAPI) activity(ctx context.Context, users []homeCloudUser) ([]homeCloudUser, error) {
	var current []struct {
		Name      string            `json:"username"`
		Protocol  string            `json:"protocol"`
		Remote    string            `json:"remote_address"`
		At        int64             `json:"connection_time"`
		Transfers []json.RawMessage `json:"active_transfers"`
	}
	if a.call(ctx, "GET", "connections", nil, &current) != 200 {
		return nil, E(cloudUserUnavailable, 502)
	}
	byName := map[string]*homeCloudUser{}
	for i := range users {
		byName[users[i].Username] = &users[i]
	}
	for _, c := range current {
		u := byName[c.Name]
		if u == nil || !validCloudProtocol(c.Protocol) || len(u.Connections) >= 64 {
			continue
		}
		host, _, e := net.SplitHostPort(c.Remote)
		if e != nil {
			host = c.Remote
		}
		ip := ""
		if v, e := netip.ParseAddr(host); e == nil {
			ip = v.Unmap().WithZone("").String()
		}
		u.Connections = append(u.Connections, cloudAccessEvent{At: c.At, Protocol: c.Protocol, Remote: ip, Transfers: len(c.Transfers)})
	}
	readCloudHistory(cloudLoginLog, cloudAccountID, byName)
	return users, nil
}
