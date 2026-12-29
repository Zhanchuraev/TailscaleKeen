package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// The built-in release is the minimum for future installs. A network failure
// must never silently select this version in place of the requested release.
const (
	awgBase         = "1.106.7"
	awgTag          = "v" + awgBase
	awgLong         = "1.106.7-ta0f12908f"
	awgRepo         = "LiuTangLei/tailscale"
	awgAPI          = "https://api.github.com/repos/" + awgRepo + "/releases/latest"
	awgDownloadBase = "https://github.com/" + awgRepo + "/releases/download/"
	awgCLISHA       = "2df098fd51772ab065e29cdf3f95530b529e967dd71500bf24adb587dc3d49d2"
	awgDaemonSHA    = "4eacfcc49243e9c775cf4f397e2fd4afa3985763f47222c6485a9a84c1292505"
	awgTargetSuffix = "-linux-arm64"
	awgBinaryLimit  = 96 << 20
)

type awgPair [2]struct {
	name, sum string
	size      int64
}

// The disk format stores identities only, never a caller-provided URL or path.
type awgBuild struct {
	Tag   string  `json:"tag"`
	Base  string  `json:"base"`
	Long  string  `json:"long"`
	Files awgPair `json:"files"`
}

type awgSavedFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func (p awgPair) MarshalJSON() ([]byte, error) {
	var saved [2]awgSavedFile
	for i, f := range p {
		saved[i] = awgSavedFile{f.name, f.sum, f.size}
	}
	return json.Marshal(saved)
}

func (p *awgPair) UnmarshalJSON(raw []byte) error {
	var saved []awgSavedFile
	if json.Unmarshal(raw, &saved) != nil || len(saved) != len(p) {
		return errors.New("invalid AWG file pair")
	}
	for i, v := range saved {
		p[i].name, p[i].sum, p[i].size = v.Name, v.SHA256, v.Size
	}
	return nil
}

var awgFiles = awgPair{
	{"tailscale", awgCLISHA, 32264883},
	{"tailscaled", awgDaemonSHA, 47099225},
}

// Older ARM64 releases are recognized only. Hashes and exact lengths come
// from the upstream GitHub assets and their corresponding BUILD-MANIFEST.
var awgKnownPairs = map[string]awgPair{
	awgTag: awgFiles,
	"v1.106.6-fix.1": {
		{"tailscale", "65298c1a8acf2b5bb8f55d508f123fe7ab54e0e4e57cc9cf46cfd33111bced2a", 32264883},
		{"tailscaled", "38f29b0fb082d32df41033b0c03f1b8ea658fa6885e25fa94f54d806bc1c4e18", 47099225},
	},
	"v1.106.6": {
		{"tailscale", "307838dc9919d40f2d0753c3dff36756ca048234c42ba121179bfe8003ae333b", 32264883},
		{"tailscaled", "c548d7cfe1438715e331990f30f0a428cae12787a399c1de8cf70fc2b7378a6d", 47097985},
	},
	"v1.106.4-r4": {
		{"tailscale", "fdb2cf8caa089a39c3741c33ea7d0d8748ce8083e3224d664bbfbcc06bae3fcd", 32262642},
		{"tailscaled", "8a7d95d478b7fd2daa66cf35439a6aad32f05b7ee86f0b8ce28d7f81163c02fd", 47092967},
	},
	"v1.106.4-r3": {
		{"tailscale", "93944b2b69e95fb444cbd7384791a458b1e1110dd3ffeed76989f180535c814c", 32262530},
		{"tailscaled", "8cbbab8684f76a2236906a9b9ed3040cf03555fac3b1ffb272506c237a7f85b5", 47088617},
	},
	"v1.106.4-r2": {
		{"tailscale", "ce05ca3398adfb655991addfd17263185f057b93a0a3fd435aa18639786bc0b1", 32262505},
		{"tailscaled", "1dd827f150763e7eb28045f3049c0a1690d709ca9dc8112d300c3af908c33dcf", 47085037},
	},
	"v1.106.4-r1": {
		{"tailscale", "2e12edc536ff64a899d1ebc94133a5c7b9d1793125c21394e45ca52ede261170", 32262665},
		{"tailscaled", "629a7cb74c26a6efdb09045156245db26b224f4561930c9c3300f53cb7a209ff", 47082643},
	},
	"v1.106.4": {
		{"tailscale", "b2dd263863d69b779eed1f349d66c2b081d5315d966e311e1fad73b8039eba4f", 32263121},
		{"tailscaled", "4d1ef98b606345cd3737881ddd3de0848e3647a34ca6b2893ae8afbafd115681", 47083943},
	},
}

// long_version in each release's BUILD-MANIFEST.json identifies the running
// daemon independently of the two on-disk binaries.
var awgRunningVersions = map[string]string{
	awgTag:           awgLong,
	"v1.106.6-fix.1": "1.106.6-fix.1-td68aa342a",
	"v1.106.6":       "1.106.6-t84ee30214",
	"v1.106.4-r4":    "1.106.4-r4-tfa57a5b44",
	"v1.106.4-r3":    "1.106.4-r3-t2e4922239",
	"v1.106.4-r2":    "1.106.4-239-t6a92d9121",
	"v1.106.4-r1":    "1.106.4-234-t39c34a3cb",
	"v1.106.4":       "1.106.4-231-t0c9ba9514",
}

var (
	awgTagRE         = regexp.MustCompile(`^v(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})(?:-(?:r|fix\.)([1-9][0-9]{0,5}))?$`)
	awgCommitRE      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	awgShortCommitRE = regexp.MustCompile(`^[0-9a-f]{9}$`)
	awgSumRE         = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func awgNewer(a, b string) bool {
	aa, bb := awgTagRE.FindStringSubmatch(a), awgTagRE.FindStringSubmatch(b)
	if aa == nil || bb == nil {
		return false
	}
	for i := 1; i < len(aa); i++ {
		x, _ := strconv.Atoi(aa[i])
		y, _ := strconv.Atoi(bb[i])
		if x != y {
			return x > y
		}
	}
	// On an equal revision number prefer the newer -fix.N naming scheme.
	return strings.Contains(a, "-fix.") && !strings.Contains(b, "-fix.")
}

func awgBaseFor(tag string) string {
	base, _, _ := strings.Cut(strings.TrimPrefix(tag, "v"), "-")
	return base
}

func (b awgBuild) downloadURL(name string) string {
	if !awgTagRE.MatchString(b.Tag) || (name != "tailscale" && name != "tailscaled") {
		return ""
	}
	return awgDownloadBase + b.Tag + "/" + name + awgTargetSuffix
}

// valid also recognizes a historical release during migration. It checks a
// saved identity, not the binaries on disk or permission to install them.
func (b awgBuild) valid() bool {
	if !awgTagRE.MatchString(b.Tag) || b.Base != awgBaseFor(b.Tag) {
		return false
	}
	if known, ok := awgKnownPairs[b.Tag]; ok {
		return b.Files == known && b.Long == awgRunningVersions[b.Tag] && b.Long != ""
	}
	prefix := b.Tag[1:] + "-t"
	commit, ok := strings.CutPrefix(b.Long, prefix)
	if !awgNewer(b.Tag, awgTag) || !ok || !awgShortCommitRE.MatchString(commit) || b.Files[0].sum == b.Files[1].sum {
		return false
	}
	for i, f := range b.Files {
		if f.name != awgFiles[i].name || f.size < 1<<20 || f.size > awgBinaryLimit || !awgSumRE.MatchString(f.sum) || f.sum == strings.Repeat("0", 64) {
			return false
		}
		// A relabeled old binary could invalidate rollback and downgrade checks.
		for _, old := range awgKnownPairs {
			if old[0].sum == f.sum || old[1].sum == f.sum {
				return false
			}
		}
	}
	return true
}
