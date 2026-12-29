package main

// Both restoration modes write only to a newly-created private directory.
// Preflight may inspect a different hardware profile but can never extract it.
import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

type rescueMode int

const (
	rescueExact rescueMode = iota
	rescuePreview
	rescuePortable
	rescueStatusLimit = 4 << 20
)

func rescueMatch(src, dst rescueInfo) bool {
	return src.Arch == dst.Arch && src.Model == dst.Model && src.Firmware == dst.Firmware
}

func rescueMachineValid(m rescueInfo) bool {
	for _, value := range []string{m.Model, m.Arch, m.Firmware} {
		if strings.TrimSpace(value) == "" || len(value) > 256 || strings.ContainsAny(value, "\r\n\t\x00") {
			return false
		}
	}
	return true
}

// On new hardware limit migration to a review copy of ordinary configuration
// files. Init scripts, links, firmware, opkg feeds, node and admin identities
// do not belong in this tree. Configs themselves can still contain secrets.
func rescueSetting(h *tar.Header) bool {
	if h.Typeflag != tar.TypeReg || h.Mode&0111 != 0 || !strings.HasPrefix(h.Name, "opt/etc/") {
		return false
	}
	name := strings.ToLower(strings.TrimPrefix(h.Name, "opt/etc/"))
	component, _, _ := strings.Cut(name, "/")
	switch component {
	case "init.d", "ndm", "opkg", "opkg.conf", "dropbear", "ssh", "tailscale", "tailscale-panel", "tailscalekeen", "cron.d", "crontabs", "ssl", "shadow", "passwd", "group", "gshadow":
		return false
	}
	switch path.Ext(name) {
	case ".conf", ".cnf", ".ini", ".cfg", ".json", ".yaml", ".yml", ".toml", ".xml", ".properties", ".config":
		return true
	case "":
		return strings.HasPrefix(name, "config/") || path.Base(name) == "config"
	}
	return false
}

// Rewind the same descriptor rather than resolving the path again. A short
// write, read error or byte mismatch aborts the entire staging directory.
func rescueWriteChecked(root *os.Root, name string, perm fs.FileMode, src io.Reader, buf []byte) error {
	f, e := root.OpenFile(name, os.O_CREATE|os.O_RDWR|os.O_EXCL, perm)
	if e != nil {
		return e
	}
	defer f.Close()
	input := sha256.New()
	n, e := io.CopyBuffer(io.MultiWriter(f, input), src, buf)
	if e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	output := sha256.New()
	m, e := io.CopyBuffer(output, io.LimitReader(f, n+1), buf)
	if e != nil || n != m || !bytes.Equal(input.Sum(nil), output.Sum(nil)) {
		return errRescue
	}
	return f.Close()
}

var rescuePackageName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9+._-]{0,80}$")
var rescueVersion = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9.:_+~-]{0,127}$")

// Do not return opkg's raw database, descriptions, conffiles or feed URLs.
// The TSV is an inventory for an operator, never input to a shell.
func rescuePackages(status string) string {
	rows := map[string]string{}
	var name, version string
	var installed bool
	for line := range strings.SplitSeq(status+"\n\n", "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			if installed {
				if !rescuePackageName.MatchString(name) || !rescueVersion.MatchString(version) || len(rows) >= 4096 {
					return ""
				}
				if prev := rows[name]; prev != "" && prev != version {
					return ""
				}
				rows[name] = version
			}
			name, version, installed = "", "", false
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch key {
		case "Package":
			name = value
		case "Version":
			version = value
		case "Status":
			installed = strings.HasSuffix(value, " installed")
		}
	}
	list := make([]string, 0, len(rows))
	for key, value := range rows {
		list = append(list, key+"\t"+value+"\n")
	}
	sort.Strings(list)
	return strings.Join(list, "")
}

func rescueLocalPackages() string {
	for _, file := range []string{"/opt/lib/opkg/status", "/opt/var/lib/opkg/status"} {
		st, e := os.Lstat(file)
		if e != nil || !st.Mode().IsRegular() || st.Size() > rescueStatusLimit {
			continue
		}
		f, e := os.Open(file)
		if e != nil {
			continue
		}
		b, e := io.ReadAll(io.LimitReader(f, rescueStatusLimit+1))
		f.Close()
		if e == nil && len(b) <= rescueStatusLimit {
			if rows := rescuePackages(string(b)); rows != "" {
				return rows
			}
		}
	}
	return ""
}

func rescuePackageDiff(source, target string) M {
	installed := map[string]string{}
	for row := range strings.SplitSeq(target, "\n") {
		if name, version, ok := strings.Cut(row, "\t"); ok {
			installed[name] = version
		}
	}
	missing, changed, count := 0, 0, 0
	rows := []M{}
	for row := range strings.SplitSeq(source, "\n") {
		name, version, ok := strings.Cut(row, "\t")
		if !ok {
			continue
		}
		count++
		local := installed[name]
		if target != "" {
			if local == "" {
				missing++
			} else if local != version {
				changed++
			}
		}
		// Cap the status response; write the complete inventory to USB.
		if len(rows) < 256 {
			rows = append(rows, M{"name": name, "archive": version, "local": local})
		}
	}
	return M{"count": count, "compared": target != "", "missing": missing, "changed": changed, "rows": rows}
}
