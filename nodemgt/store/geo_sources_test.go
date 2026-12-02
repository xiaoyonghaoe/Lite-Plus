package store

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/nuomiiiii/lite/nodemgt/models"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolveGeoAssetURLVariants(t *testing.T) {
	cfg := GeoRepoConfig{Repo: "xiaoyonghaoe/geo-rules", Branch: "release"}
	u, err := ResolveGeoAssetURL(cfg, "manifest.json")
	require.NoError(t, err)
	require.Equal(t, "https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/release/manifest.json", u)

	cfg.MirrorBaseURL = "https://cdn.jsdelivr.net/gh"
	u, err = ResolveGeoAssetURL(cfg, "srs/geosite/cn.srs")
	require.NoError(t, err)
	require.Equal(t, "https://cdn.jsdelivr.net/gh/xiaoyonghaoe/geo-rules@release/srs/geosite/cn.srs", u)

	cfg.MirrorBaseURL = "https://gh-proxy.com/https://raw.githubusercontent.com"
	u, err = ResolveGeoAssetURL(cfg, "dat/geosite.dat")
	require.NoError(t, err)
	require.Equal(t, "https://gh-proxy.com/https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/release/dat/geosite.dat", u)

	_, err = ResolveGeoAssetURL(cfg, "../etc/passwd")
	require.Error(t, err)

	_, err = ResolveGeoAssetURL(GeoRepoConfig{}, "manifest.json")
	require.Error(t, err)
}

func TestSyncGeoRepoAndSnapshot(t *testing.T) {
	manifestJSON := `{
  "schema_version": 1,
  "version": "2026.11.30-0800",
  "generated_at": "2026-11-30T08:00:00Z",
  "strict_parity": true,
  "dat": {
    "geosite": { "path": "dat/geosite.dat", "sha256": "aaa111", "size": 100 },
    "geoip": { "path": "dat/geoip.dat", "sha256": "bbb222", "size": 200 }
  },
  "rules": {
    "geosite": [
      {
        "code": "cn",
        "label": "中国大陆",
        "group": "直连",
        "count": 10,
        "in_dat": true,
        "srs": { "path": "srs/geosite/cn.srs", "sha256": "ccc333", "size": 50 },
        "shadowrocket": { "list_path": "shadowrocket/geosite/cn.list", "list_sha256": "ddd444", "list_size": 60, "list_count": 10, "domainset_path": "shadowrocket/domainset/cn.txt" }
      }
    ],
    "geoip": [
      {
        "code": "cn",
        "label": "中国大陆 IP",
        "group": "直连",
        "count": 5,
        "in_dat": true,
        "srs": { "path": "srs/geoip/cn.srs", "sha256": "eee555", "size": 40 }
      }
    ]
  }
}`
	baseURL := "https://geo.example.test"
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/manifest.json" {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("not found")),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(manifestJSON)),
				Request:    r,
			}, nil
		}),
	}

	st := testDB(t)
	_, err := st.SetGeoRepoConfig(GeoRepoConfig{
		Repo:          "xiaoyonghaoe/geo-rules",
		Branch:        "release",
		MirrorBaseURL: baseURL,
	})
	require.NoError(t, err)

	state, changed, err := st.SyncGeoRepo(context.Background(), client)
	require.NoError(t, err)
	require.True(t, changed)
	require.NotNil(t, state.Manifest)
	require.Equal(t, "2026.11.30-0800", state.Manifest.Version)

	// Second sync with same version reports changed=false.
	_, changed, err = st.SyncGeoRepo(context.Background(), client)
	require.NoError(t, err)
	require.False(t, changed)

	routes := []models.Route{
		{Enabled: true, RuleJSON: `{"outbound_id":"direct","domain":"geosite:cn","ip":"geoip:cn"}`},
	}
	snap := st.BuildGeoRepoSnapshot(routes)
	require.NotNil(t, snap)
	require.Equal(t, "2026.11.30-0800", snap.Version)
	require.Equal(t, baseURL+"/dat/geosite.dat", snap.DatURLs["geosite.dat"])
	require.Equal(t, "aaa111", snap.DatSHA256["geosite.dat"])
	require.Equal(t, baseURL+"/srs/geosite/cn.srs", snap.SRSURLs["geosite:cn"])
	require.Equal(t, "ccc333", snap.SRSSHA256["geosite:cn"])
	require.Equal(t, baseURL+"/srs/geoip/cn.srs", snap.SRSURLs["geoip:cn"])
	require.Equal(t, "eee555", snap.SRSSHA256["geoip:cn"])
}

func TestGeoManifestImmutableRefPinning(t *testing.T) {
	manifestJSON := `{
  "schema_version": 1,
  "version": "2026.12.02-0650",
  "ref": "r-2026.12.02-0650",
  "generated_at": "2026-12-02T06:50:00Z",
  "strict_parity": true,
  "dat": {
    "geosite": { "path": "dat/geosite.dat", "sha256": "aaa111", "size": 100 },
    "geoip": { "path": "dat/geoip.dat", "sha256": "bbb222", "size": 200 }
  },
  "rules": {
    "geosite": [
      {
        "code": "cn",
        "label": "中国大陆",
        "group": "直连",
        "count": 10,
        "in_dat": true,
        "srs": { "path": "srs/geosite/cn.srs", "sha256": "ccc333", "size": 50 }
      }
    ],
    "geoip": []
  }
}`
	var fetchedURL string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			fetchedURL = r.URL.String()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(manifestJSON)),
				Request:    r,
			}, nil
		}),
	}

	st := testDB(t)
	_, err := st.SetGeoRepoConfig(GeoRepoConfig{
		Repo:   "xiaoyonghaoe/geo-rules",
		Branch: "release",
	})
	require.NoError(t, err)

	state, changed, err := st.SyncGeoRepo(context.Background(), client)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/release/manifest.json", fetchedURL)
	require.Equal(t, "r-2026.12.02-0650", state.Manifest.Ref)

	srsURL, sha, ver, err := st.ResolveSRSAsset("geosite", "cn")
	require.NoError(t, err)
	require.Equal(t, "https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/r-2026.12.02-0650/srs/geosite/cn.srs", srsURL)
	require.Equal(t, "ccc333", sha)
	require.Equal(t, "2026.12.02-0650", ver)

	routes := []models.Route{
		{Enabled: true, RuleJSON: `{"outbound_id":"direct","domain":"geosite:cn"}`},
	}
	snap := st.BuildGeoRepoSnapshot(routes)
	require.NotNil(t, snap)
	require.Equal(t, "r-2026.12.02-0650", snap.Branch)
	require.Equal(t, "https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/r-2026.12.02-0650", snap.BaseURL)
	require.Equal(t, "https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/r-2026.12.02-0650/dat/geosite.dat", snap.DatURLs["geosite.dat"])
	require.Equal(t, "https://raw.githubusercontent.com/xiaoyonghaoe/geo-rules/r-2026.12.02-0650/srs/geosite/cn.srs", snap.SRSURLs["geosite:cn"])

	// Invalid ref with path traversal must be rejected.
	_, err = ValidateGeoManifest([]byte(`{"schema_version":1,"version":"v1","ref":"../main","rules":{"geosite":[],"geoip":[]}}`))
	require.Error(t, err)
}
