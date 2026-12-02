package store

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nuomiiiii/lite/nodemgt/models"
)

// ValidateGeoManifest validates and normalizes a manifest.json downloaded from the user's GitHub repository.
func ValidateGeoManifest(raw []byte) (*GeoManifest, error) {
	var mf GeoManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, fmt.Errorf("invalid manifest.json: %w", err)
	}
	if mf.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported manifest schema_version %d (expected 1)", mf.SchemaVersion)
	}
	mf.Version = strings.TrimSpace(mf.Version)
	if mf.Version == "" {
		return nil, fmt.Errorf("manifest version is required")
	}
	if mf.Ref != "" {
		ref, err := CleanGeoRef(mf.Ref)
		if err != nil {
			return nil, fmt.Errorf("invalid manifest ref: %w", err)
		}
		mf.Ref = ref
	}
	if mf.Dat.Geosite != nil && mf.Dat.Geosite.Path != "" {
		p, err := CleanGeoRelPath(mf.Dat.Geosite.Path)
		if err != nil {
			return nil, fmt.Errorf("invalid dat.geosite.path: %w", err)
		}
		mf.Dat.Geosite.Path = p
	}
	if mf.Dat.GeoIP != nil && mf.Dat.GeoIP.Path != "" {
		p, err := CleanGeoRelPath(mf.Dat.GeoIP.Path)
		if err != nil {
			return nil, fmt.Errorf("invalid dat.geoip.path: %w", err)
		}
		mf.Dat.GeoIP.Path = p
	}
	var err error
	if mf.Rules.Geosite, err = normalizeManifestRules("geosite", mf.Rules.Geosite); err != nil {
		return nil, err
	}
	if mf.Rules.GeoIP, err = normalizeManifestRules("geoip", mf.Rules.GeoIP); err != nil {
		return nil, err
	}
	for i := range mf.ShadowrocketConfs {
		p, err := CleanGeoRelPath(mf.ShadowrocketConfs[i].Path)
		if err != nil {
			return nil, fmt.Errorf("invalid shadowrocket_confs[%d].path: %w", i, err)
		}
		mf.ShadowrocketConfs[i].Path = p
	}
	return &mf, nil
}

func normalizeManifestRules(kind string, rows []GeoManifestRuleEntry) ([]GeoManifestRuleEntry, error) {
	out := make([]GeoManifestRuleEntry, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		code := strings.ToLower(strings.TrimSpace(r.Code))
		if !validGeoCodeRe.MatchString(code) {
			return nil, fmt.Errorf("invalid %s rule code %q", kind, r.Code)
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		r.Code = code
		if strings.TrimSpace(r.Label) == "" {
			r.Label = kind + ":" + code
		}
		if strings.TrimSpace(r.Group) == "" {
			r.Group = "默认"
		}
		if r.SRS != nil && r.SRS.Path != "" {
			p, err := CleanGeoRelPath(r.SRS.Path)
			if err != nil {
				return nil, fmt.Errorf("invalid %s:%s srs.path: %w", kind, code, err)
			}
			r.SRS.Path = p
		}
		if r.Shadowrocket != nil {
			if r.Shadowrocket.ListPath != "" {
				p, err := CleanGeoRelPath(r.Shadowrocket.ListPath)
				if err != nil {
					return nil, fmt.Errorf("invalid %s:%s shadowrocket.list_path: %w", kind, code, err)
				}
				r.Shadowrocket.ListPath = p
			}
			if r.Shadowrocket.DomainSetPath != "" {
				p, err := CleanGeoRelPath(r.Shadowrocket.DomainSetPath)
				if err != nil {
					return nil, fmt.Errorf("invalid %s:%s shadowrocket.domainset_path: %w", kind, code, err)
				}
				r.Shadowrocket.DomainSetPath = p
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// SyncGeoRepo fetches manifest.json from the configured GitHub repository, validates it,
// persists GeoRepoState, and returns whether the manifest version changed.
func (s *Store) SyncGeoRepo(ctx context.Context, client *http.Client) (state GeoRepoState, versionChanged bool, err error) {
	prev := s.GeoRepoState()
	cfg := s.GeoRepoConfig()
	nowStr := time.Now().UTC().Format(time.RFC3339)

	recordErr := func(syncErr error) (GeoRepoState, bool, error) {
		next := prev
		next.LastSyncAt = nowStr
		next.LastError = syncErr.Error()
		_ = s.SetGeoRepoState(next)
		return next, false, syncErr
	}

	manifestURL, err := ResolveGeoAssetURL(cfg, "manifest.json")
	if err != nil {
		return recordErr(err)
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return recordErr(err)
	}
	req.Header.Set("User-Agent", "Lite-Plus")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return recordErr(fmt.Errorf("fetch %s: %w", manifestURL, err))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return recordErr(fmt.Errorf("read %s: %w", manifestURL, readErr))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return recordErr(fmt.Errorf("fetch %s: HTTP %d", manifestURL, resp.StatusCode))
	}
	mf, err := ValidateGeoManifest(body)
	if err != nil {
		return recordErr(err)
	}
	prevVer := ""
	if prev.Manifest != nil {
		prevVer = prev.Manifest.Version
	}
	next := GeoRepoState{
		Manifest:   mf,
		LastSyncAt: nowStr,
		LastError:  "",
	}
	if err := s.SetGeoRepoState(next); err != nil {
		return prev, false, err
	}
	return next, mf.Version != prevVer, nil
}

// GeoRepoSyncDue reports whether periodic auto-sync should run now.
func (s *Store) GeoRepoSyncDue(now time.Time) bool {
	cfg := s.GeoRepoConfig()
	if strings.TrimSpace(cfg.Repo) == "" || cfg.RefreshIntervalHours <= 0 {
		return false
	}
	state := s.GeoRepoState()
	if state.LastSyncAt == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, state.LastSyncAt)
	if err != nil {
		return true
	}
	return now.Sub(last) >= time.Duration(cfg.RefreshIntervalHours)*time.Hour
}

// NodeIDsWithGeoRoutes returns all distinct node UUIDs that have at least one enabled route using geosite/geoip.
func (s *Store) NodeIDsWithGeoRoutes() ([]string, error) {
	routes, err := s.ListRoutes("")
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	var out []string
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		gs, gi := collectGeoCodesFromRoutes([]models.Route{r})
		if len(gs) == 0 && len(gi) == 0 {
			continue
		}
		for _, id := range RouteNodeUUIDs(r) {
			if id == "" {
				continue
			}
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
	}
	return out, nil
}
