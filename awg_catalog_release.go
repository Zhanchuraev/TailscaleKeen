package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

const (
	awgManifestName  = "BUILD-MANIFEST.json"
	awgSumsName      = "SHA256SUMS"
	awgAPILimit      = 512 << 10
	awgManifestLimit = 128 << 10
	awgSumsLimit     = 64 << 10
)

type awgGitHubAsset struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	URL    string `json:"browser_download_url"`
}

type awgGitHubRelease struct {
	Tag        string           `json:"tag_name"`
	Draft      *bool            `json:"draft"`
	Prerelease *bool            `json:"prerelease"`
	URL        string           `json:"html_url"`
	Assets     []awgGitHubAsset `json:"assets"`
}

type awgManifestAsset struct {
	Name     string `json:"name"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
	Platform string `json:"platform"`
	Long     string `json:"linked_long_version"`
	Engines  *bool  `json:"links_packet_engines"`
}

type awgManifest struct {
	Tag    string             `json:"release_tag"`
	Commit string             `json:"source_commit"`
	Dirty  *bool              `json:"source_dirty"`
	Long   string             `json:"long_version"`
	Assets []awgManifestAsset `json:"assets"`
}

type awgMetadataReader func(url string, limit int64) (string, error)

var (
	errAWGFetch   = errors.New("Не удалось проверить выпуски Tailscale-AWG на GitHub.")
	errAWGRelease = errors.New("Не удалось подтвердить выпуск Tailscale-AWG на GitHub.")
)

// All four assets must be present in one stable release. Download URLs are
// constructed here from literal filenames, never followed from response data.
func (r awgGitHubRelease) requiredAssets() (map[string]awgGitHubAsset, bool) {
	if r.Draft == nil || *r.Draft || r.Prerelease == nil || *r.Prerelease || !awgTagRE.MatchString(r.Tag) ||
		awgNewer(awgTag, r.Tag) || r.URL != "https://github.com/"+awgRepo+"/releases/tag/"+r.Tag {
		return nil, false
	}
	limits := map[string]int64{awgManifestName: awgManifestLimit, awgSumsName: awgSumsLimit}
	for _, f := range awgFiles {
		limits[f.name+awgTargetSuffix] = awgBinaryLimit
	}
	out := make(map[string]awgGitHubAsset, len(limits))
	for _, a := range r.Assets {
		maxSize, needed := limits[a.Name]
		if !needed {
			continue
		}
		_, dup := out[a.Name]
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		if dup || a.State != "uploaded" || a.Size <= 0 || a.Size > maxSize || !ok || !awgSumRE.MatchString(digest) ||
			a.URL != awgDownloadBase+r.Tag+"/"+a.Name {
			return nil, false
		}
		out[a.Name] = a
	}
	return out, len(out) == len(limits)
}

func (a awgGitHubAsset) read(tag string, fetch awgMetadataReader) (string, error) {
	body, err := fetch(awgDownloadBase+tag+"/"+a.Name, a.Size)
	if err != nil {
		return "", errAWGFetch
	}
	if int64(len(body)) != a.Size {
		return "", errAWGRelease
	}
	digest := sha256.Sum256([]byte(body))
	if "sha256:"+hex.EncodeToString(digest[:]) != a.Digest {
		return "", errAWGRelease
	}
	return body, nil
}

// Check release consistency within the publisher's repository. These hashes
// do not provide an independent signature from Tailscale.
func awgCheckSums(raw string, assets map[string]awgGitHubAsset) bool {
	matched := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 || !awgSumRE.MatchString(fields[0]) {
			return false
		}
		name := strings.TrimPrefix(fields[1], "*")
		asset, needed := assets[name]
		if !needed {
			continue
		}
		if name == awgSumsName || matched[name] || asset.Digest != "sha256:"+fields[0] {
			return false
		}
		matched[name] = true
	}
	return len(matched) == len(assets)-1
}

func (m awgManifest) build(tag string, assets map[string]awgGitHubAsset) (awgBuild, error) {
	if m.Tag != tag || m.Dirty == nil || *m.Dirty || !awgCommitRE.MatchString(m.Commit) || m.Long != strings.TrimPrefix(tag, "v")+"-t"+m.Commit[:9] {
		return awgBuild{}, errAWGRelease
	}
	build := awgBuild{Tag: tag, Base: awgBaseFor(tag), Long: m.Long}
	for i, expected := range awgFiles {
		wanted := expected.name + awgTargetSuffix
		meta := assets[wanted]
		for _, entry := range m.Assets {
			if entry.Name != wanted {
				continue
			}
			f := &build.Files[i]
			if f.name != "" || entry.Bytes != meta.Size || meta.Digest != "sha256:"+entry.SHA256 ||
				entry.Long != build.Long || entry.Platform != "linux/arm64" || entry.Engines == nil || *entry.Engines != (expected.name == "tailscaled") {
				return awgBuild{}, errAWGRelease
			}
			f.name, f.sum, f.size = expected.name, entry.SHA256, entry.Bytes
		}
	}
	if !build.valid() {
		return awgBuild{}, errAWGRelease
	}
	return build, nil
}

// No fallback to a previous release. An unavailable source and an inconsistent
// source both stop an install before any binary or profile is touched.
func resolveAWGBuild(fetch awgMetadataReader) (awgBuild, error) {
	raw, err := fetch(awgAPI, awgAPILimit)
	if err != nil {
		return awgBuild{}, errAWGFetch
	}
	var r awgGitHubRelease
	if len(raw) > awgAPILimit || json.Unmarshal([]byte(raw), &r) != nil {
		return awgBuild{}, errAWGRelease
	}
	assets, ok := r.requiredAssets()
	if !ok {
		return awgBuild{}, errAWGRelease
	}
	sums, err := assets[awgSumsName].read(r.Tag, fetch)
	if err != nil {
		return awgBuild{}, err
	}
	if !awgCheckSums(sums, assets) {
		return awgBuild{}, errAWGRelease
	}
	manifest, err := assets[awgManifestName].read(r.Tag, fetch)
	if err != nil {
		return awgBuild{}, err
	}
	var m awgManifest
	if json.Unmarshal([]byte(manifest), &m) != nil {
		return awgBuild{}, errAWGRelease
	}
	return m.build(r.Tag, assets)
}
