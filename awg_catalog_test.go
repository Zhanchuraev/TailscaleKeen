package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestAWGRevisionOrder(t *testing.T) {
	ordered := []string{"v1.106.4", "v1.106.4-r1", "v1.106.4-r2", "v1.106.4-r3", "v1.106.4-r4", "v1.106.4-r10", "v1.106.5", "v1.106.6", "v1.106.6-fix.1", awgTag, "v1.106.7-r1", "v1.106.7-fix.1", "v1.106.7-fix.2", "v1.106.7-fix.10", "v1.108.2-r1", "v2.0.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			if awgNewer(a, b) != (i > j) {
				t.Fatal(a, b)
			}
		}
	}
	for _, bad := range []string{"1.106.4-r3", "v1.106.4-rc1", "v1.106.4-r0", "v1.106.4-r03", "v1.106.4-r3/other", "v2.999999.0", "v1.106.5\n", "v1.106.7-fix1", "v1.106.7-fix.0", "v1.106.7-fix.01", "v1.106.7-fix.1?x", "v1.106.7-fix.1/..", "v1.106.7-fix.1-r1"} {
		if awgTagRE.MatchString(bad) || awgNewer(bad, awgTag) {
			t.Fatal(bad)
		}
	}
}

func TestAWGKnownBuildIdentity(t *testing.T) {
	for tag, pair := range awgKnownPairs {
		b := awgBuild{Tag: tag, Base: awgBaseFor(tag), Long: awgRunningVersions[tag], Files: pair}
		if !b.valid() {
			t.Fatal("missing historic identity", tag)
		}
		raw, err := json.Marshal(b)
		var read awgBuild
		if err != nil || json.Unmarshal(raw, &read) != nil || read != b || !read.valid() {
			t.Fatal("identity round trip", tag)
		}
		read.Files[0].sum = strings.Repeat("a", 64)
		if read.valid() {
			t.Fatal("changed CLI accepted", tag)
		}
		read = b
		read.Files[1].size++
		if read.valid() {
			t.Fatal("changed daemon accepted", tag)
		}
		read = b
		read.Long += "0"
		if read.valid() {
			t.Fatal("changed daemon identity accepted", tag)
		}
	}
	for _, raw := range []string{"null", "[]", "[{}]", "[{},{},{}]"} {
		var p awgPair
		if json.Unmarshal([]byte(raw), &p) == nil {
			t.Error("wrong length", raw)
		}
	}
}

type awgTestCatalog struct {
	release           awgGitHubRelease
	manifest          awgManifest
	sums, manifestRaw string
}

func awgTestSHA(value string) string {
	h := sha256.Sum256([]byte(value))
	return hex.EncodeToString(h[:])
}

func newAWGTestCatalog(tag string) *awgTestCatalog {
	var no bool
	c := &awgTestCatalog{}
	c.release = awgGitHubRelease{Tag: tag, Draft: &no, Prerelease: &no, URL: "https://github.com/" + awgRepo + "/releases/tag/" + tag}
	commit := "a0f12908fb622fd0827be4ab3aa50816463291b8"
	c.manifest = awgManifest{Tag: tag, Commit: commit, Dirty: &no, Long: tag[1:] + "-t" + commit[:9]}
	for i, f := range awgFiles {
		if tag != awgTag {
			f.sum = awgTestSHA(f.name + tag)
			f.size += 17
		}
		name := f.name + awgTargetSuffix
		c.add(name, f.sum, f.size)
		links := i == 1
		c.manifest.Assets = append(c.manifest.Assets, awgManifestAsset{Name: name, Bytes: f.size, SHA256: f.sum, Platform: "linux/arm64", Long: c.manifest.Long, Engines: &links})
	}
	c.add("tailscale-darwin-arm64", awgTestSHA("other"), 123)
	c.seal()
	return c
}

func (c *awgTestCatalog) add(name, digest string, size int64) {
	c.release.Assets = append(c.release.Assets, awgGitHubAsset{Name: name, Size: size, Digest: "sha256:" + digest, State: "uploaded", URL: awgDownloadBase + c.release.Tag + "/" + name})
}
func (c *awgTestCatalog) seal() {
	raw, _ := json.Marshal(c.manifest)
	c.manifestRaw = string(raw)
	c.release.Assets = c.release.Assets[:3]
	c.add(awgManifestName, awgTestSHA(c.manifestRaw), int64(len(c.manifestRaw)))
	c.sums = ""
	for _, a := range c.release.Assets {
		c.sums += strings.TrimPrefix(a.Digest, "sha256:") + "  " + a.Name + "\n"
	}
	c.sealSums()
}
func (c *awgTestCatalog) sealSums() {
	c.release.Assets = c.release.Assets[:4]
	c.add(awgSumsName, awgTestSHA(c.sums), int64(len(c.sums)))
}
func (c *awgTestCatalog) reader(t *testing.T) awgMetadataReader {
	t.Helper()
	base := "https://github.com/LiuTangLei/tailscale/releases/download/" + c.release.Tag + "/"
	return func(url string, limit int64) (string, error) {
		t.Helper()
		switch url {
		case "https://api.github.com/repos/LiuTangLei/tailscale/releases/latest":
			if limit != 512<<10 {
				t.Fatal("unbounded API read")
			}
			raw, _ := json.Marshal(c.release)
			return string(raw), nil
		case base + "BUILD-MANIFEST.json":
			if limit <= 0 || limit > 128<<10 {
				t.Fatal("unbounded manifest read")
			}
			return c.manifestRaw, nil
		case base + "SHA256SUMS":
			if limit <= 0 || limit > 64<<10 {
				t.Fatal("unbounded checksum read")
			}
			return c.sums, nil
		}
		t.Fatal("unexpected download", url)
		return "", errors.New("bad path")
	}
}

func TestAWGFindsNewStableBuilds(t *testing.T) {
	for _, tag := range []string{awgTag, "v1.106.7-fix.1", "v1.106.8", "v1.108.0-r3"} {
		c := newAWGTestCatalog(tag)
		b, err := resolveAWGBuild(c.reader(t))
		if err != nil || b.Tag != tag || b.Long != c.manifest.Long || !b.valid() {
			t.Fatalf("%v: %v", tag, err)
		}
		if tag == awgTag && (b.Files != awgFiles || b.Base != awgBase || b.Long != awgLong) {
			t.Fatal("baseline mismatch")
		}
		for i, v := range c.manifest.Assets {
			if b.Files[i].sum != v.SHA256 || b.Files[i].size != v.Bytes || b.downloadURL(b.Files[i].name) != c.release.Assets[i].URL {
				t.Fatal("wrong asset", tag)
			}
		}
		if b.downloadURL("../test") != "" {
			t.Fatal("invalid download path")
		}
	}
}

func TestAWGRejectsInvalidMetadata(t *testing.T) {
	yes := true
	for _, tag := range []string{"v1.106.4-r4", "v1.106.6-fix.1", "v1.106.7-rc1", "v1.106.8/evil", "v1.106.8-r0"} {
		if _, err := resolveAWGBuild(newAWGTestCatalog(tag).reader(t)); err == nil {
			t.Fatal("unacceptable release", tag)
		}
	}
	for test, change := range map[string]func(*awgTestCatalog){
		"draft":                 func(c *awgTestCatalog) { c.release.Draft = &yes },
		"prerelease":            func(c *awgTestCatalog) { c.release.Prerelease = &yes },
		"missing flag":          func(c *awgTestCatalog) { c.release.Prerelease = nil },
		"foreign page":          func(c *awgTestCatalog) { c.release.URL += "?foreign" },
		"foreign binary":        func(c *awgTestCatalog) { c.release.Assets[0].URL = "https://example.test/cli" },
		"foreign metadata":      func(c *awgTestCatalog) { c.release.Assets[3].URL = "https://example.test/manifest" },
		"missing CLI":           func(c *awgTestCatalog) { c.release.Assets = c.release.Assets[1:] },
		"missing checksum file": func(c *awgTestCatalog) { c.release.Assets = c.release.Assets[:4] },
		"duplicate binary":      func(c *awgTestCatalog) { c.release.Assets = append(c.release.Assets, c.release.Assets[0]) },
		"duplicate sums":        func(c *awgTestCatalog) { c.release.Assets = append(c.release.Assets, c.release.Assets[4]) },
		"still uploading":       func(c *awgTestCatalog) { c.release.Assets[1].State = "new" },
		"oversize":              func(c *awgTestCatalog) { c.release.Assets[0].Size = awgBinaryLimit + 1 },
		"missing digest":        func(c *awgTestCatalog) { c.release.Assets[1].Digest = "" },
		"wrong size":            func(c *awgTestCatalog) { c.release.Assets[1].Size++ },
		"wrong digest":          func(c *awgTestCatalog) { c.release.Assets[0].Digest = "sha256:" + awgTestSHA("changed") },
		"oversize manifest":     func(c *awgTestCatalog) { c.release.Assets[3].Size = awgManifestLimit + 1 },
		"oversize sums":         func(c *awgTestCatalog) { c.release.Assets[4].Size = awgSumsLimit + 1 },
		"trailing data":         func(c *awgTestCatalog) { c.manifestRaw += " " },
		"wrong manifest hash":   func(c *awgTestCatalog) { c.manifestRaw = strings.Replace(c.manifestRaw, "linux", "other", 1) },
		"wrong sums hash":       func(c *awgTestCatalog) { c.sums = strings.Replace(c.sums, "  ", " *", 1) },
		"missing checksum":      func(c *awgTestCatalog) { _, c.sums, _ = strings.Cut(c.sums, "\n"); c.sealSums() },
		"duplicate checksums":   func(c *awgTestCatalog) { c.sums += c.sums; c.sealSums() },
		"wrong manifest checksum": func(c *awgTestCatalog) {
			c.sums = strings.Replace(c.sums, awgTestSHA(c.manifestRaw), awgTestSHA("changed"), 1)
			c.sealSums()
		},
		"dirty":                  func(c *awgTestCatalog) { c.manifest.Dirty = &yes; c.seal() },
		"wrong release tag":      func(c *awgTestCatalog) { c.manifest.Tag = awgTag; c.seal() },
		"wrong linked identity":  func(c *awgTestCatalog) { c.manifest.Assets[1].Long = awgLong; c.seal() },
		"wrong commit":           func(c *awgTestCatalog) { c.manifest.Commit = strings.Repeat("b", 40); c.seal() },
		"bad commit length":      func(c *awgTestCatalog) { c.manifest.Commit = "b"; c.seal() },
		"wrong arch":             func(c *awgTestCatalog) { c.manifest.Assets[0].Platform = "linux/amd64"; c.seal() },
		"no packet engine":       func(c *awgTestCatalog) { c.manifest.Assets[1].Engines = c.manifest.Assets[0].Engines; c.seal() },
		"missing platform":       func(c *awgTestCatalog) { c.manifest.Assets = nil; c.seal() },
		"duplicate in manifest":  func(c *awgTestCatalog) { c.manifest.Assets = append(c.manifest.Assets, c.manifest.Assets[0]); c.seal() },
		"wrong hash in manifest": func(c *awgTestCatalog) { c.manifest.Assets[1].SHA256 = awgDaemonSHA; c.seal() },
		"wrong size in manifest": func(c *awgTestCatalog) { c.manifest.Assets[0].Bytes++; c.seal() },
		"relabelled historical binary": func(c *awgTestCatalog) {
			c.manifest.Assets[0].SHA256 = awgCLISHA
			c.release.Assets[0].Digest = "sha256:" + awgCLISHA
			c.seal()
		},
	} {
		t.Run(test, func(t *testing.T) {
			c := newAWGTestCatalog("v1.108.0")
			change(c)
			if b, err := resolveAWGBuild(c.reader(t)); err == nil || b != (awgBuild{}) {
				t.Fatal("invalid data accepted", b, err)
			}
		})
	}
}

func TestAWGRejectsInvalidSavedIdentity(t *testing.T) {
	c := newAWGTestCatalog("v1.108.0")
	b, err := resolveAWGBuild(c.reader(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*awgBuild){
		func(v *awgBuild) { v.Base = "1.108.1" },
		func(v *awgBuild) { v.Files[0].name = "../tailscale" },
		func(v *awgBuild) { v.Files[1].size = 0 },
		func(v *awgBuild) { v.Files[1].sum = v.Files[0].sum },
		func(v *awgBuild) { v.Files[1].sum = strings.Repeat("0", 64) },
		func(v *awgBuild) { v.Long = v.Long + "a" },
		func(v *awgBuild) { v.Tag = "v1.106.5"; v.Base = "1.106.5"; v.Long = "1.106.5-ta0f12908f" },
	} {
		v := b
		change(&v)
		if v.valid() {
			t.Fatal("invalid cached identity accepted", v)
		}
	}
}

func TestAWGCatalogNoFallback(t *testing.T) {
	for fail := 1; fail <= 3; fail++ {
		read := newAWGTestCatalog(awgTag).reader(t)
		calls := 0
		b, err := resolveAWGBuild(func(url string, limit int64) (string, error) {
			calls++
			if calls == fail {
				return "", errors.New("upstream unavailable")
			}
			return read(url, limit)
		})
		if err != errAWGFetch || b != (awgBuild{}) || calls != fail {
			t.Fatal("unexpected retry or fallback")
		}
	}
	for _, raw := range []string{"not JSON", "{}", "null", strings.Repeat("x", awgAPILimit+1)} {
		if b, err := resolveAWGBuild(func(string, int64) (string, error) { return raw, nil }); err == nil || b != (awgBuild{}) {
			t.Fatal("unexpected fallback")
		}
	}
}
