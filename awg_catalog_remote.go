package main

import (
	"context"
	"time"
)

// A fresh GitHub snapshot for each call. Share one timeout across the REST
// response, SHA256SUMS and BUILD-MANIFEST.json. The two metadata downloads
// are capped at their declared lengths in addition to the catalog ceilings.
func latestAWGBuild() (awgBuild, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := resolveAWGBuild(func(url string, limit int64) (string, error) {
		return releaseMetadataWithin(ctx, url, limit)
	})
	if err == errAWGFetch {
		return awgBuild{}, E(err.Error(), 503)
	}
	if err != nil {
		return awgBuild{}, E(err.Error(), 502)
	}
	return b, nil
}
