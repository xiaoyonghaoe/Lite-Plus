package store

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/nuomiiiii/lite/nodemgt/models"
)

const (
	SettingGeoRepoConfig = "geo_repo_config"
	SettingGeoRepoState  = "geo_repo_state"
)

var (
	validGeoRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	validGeoCodeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._!-]*$`)
	validGeoRefRe  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// GeoRepoConfig points Lite-Plus and all agents strictly to the operator's own
// GitHub rules repository (e.g. "xiaoyonghaoe/geo-rules", branch "release").
type GeoRepoConfig struct {
	Repo                 string `json:"repo"`
	Branch               string `json:"branch"`
	PathPrefix           string `json:"path_prefix"`
	MirrorBaseURL        string `json:"mirror_base_url"`
	RefreshIntervalHours int    `json:"refresh_interval_hours"`
}

type GeoManifest struct {
	SchemaVersion     int                   `json:"schema_version"`
	Version           string                `json:"version"`
	Ref               string                `json:"ref,omitempty"`
	GeneratedAt       string                `json:"generated_at"`
	StrictParity      bool                   `json:"strict_parity"`
	Dat               GeoManifestDat         `json:"dat"`
	Rules             GeoManifestRules       `json:"rules"`
	ShadowrocketConfs []GeoManifestConfFile  `json:"shadowrocket_confs,omitempty"`
}

type GeoManifestDat struct {
	Geosite *GeoManifestFile `json:"geosite,omitempty"`
	GeoIP   *GeoManifestFile `json:"geoip,omitempty"`
}

type GeoManifestFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type GeoManifestConfFile struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type GeoManifestRules struct {
	Geosite []GeoManifestRuleEntry `json:"geosite"`
	GeoIP   []GeoManifestRuleEntry `json:"geoip"`
}

type GeoManifestRuleEntry struct {
	Code         string                   `json:"code"`
	Label        string                   `json:"label"`
	Group        string                   `json:"group"`
	Count        int                      `json:"count"`
	InDat        bool                     `json:"in_dat"`
	SRS          *GeoManifestFile         `json:"srs,omitempty"`
	Shadowrocket *GeoManifestShadowrocket `json:"shadowrocket,omitempty"`
}

type GeoManifestShadowrocket struct {
	ListPath        string `json:"list_path"`
	ListSHA256      string `json:"list_sha256"`
	ListSize        int    `json:"list_size"`
	ListCount       int    `json:"list_count"`
	DomainSetPath   string `json:"domainset_path,omitempty"`
	DomainSetSHA256 string `json:"domainset_sha256,omitempty"`
	DomainSetSize   int    `json:"domainset_size,omitempty"`
	DroppedRegex    int    `json:"dropped_regex"`
}

type GeoRepoState struct {
	Manifest   *GeoManifest `json:"manifest,omitempty"`
	LastSyncAt string       `json:"last_sync_at,omitempty"`
	LastError  string       `json:"last_error,omitempty"`
}

// GeoRepoSnapshot is embedded into every node applyConfig snapshot so agents
// download .srs and .dat strictly from the operator's repository with SHA256 verification.
type GeoRepoSnapshot struct {
	Repo       string            `json:"repo,omitempty"`
	Branch     string            `json:"branch,omitempty"`
	BaseURL    string            `json:"base_url,omitempty"`
	Version    string            `json:"version,omitempty"`
	DatURLs    map[string]string `json:"dat_urls,omitempty"`
	DatSHA256  map[string]string `json:"dat_sha256,omitempty"`
	SRSBaseURL string            `json:"srs_base_url,omitempty"`
	SRSURLs    map[string]string `json:"srs_urls,omitempty"`
	SRSSHA256  map[string]string `json:"srs_sha256,omitempty"`
}

func NormalizeGeoRepoConfig(cfg GeoRepoConfig) (GeoRepoConfig, error) {
	cfg.Repo = strings.Trim(strings.TrimSpace(cfg.Repo), "/")
	cfg.Repo = strings.TrimPrefix(cfg.Repo, "https://github.com/")
	cfg.Repo = strings.TrimPrefix(cfg.Repo, "http://github.com/")
	cfg.Repo = strings.TrimSuffix(cfg.Repo, ".git")
	cfg.Repo = strings.Trim(cfg.Repo, "/")
	if cfg.Repo != "" && !validGeoRepoRe.MatchString(cfg.Repo) {
		return cfg, fmt.Errorf("%w: repo must be in owner/repo format", ErrInvalid)
	}
	cfg.Branch = strings.Trim(strings.TrimSpace(cfg.Branch), "/")
	if cfg.Branch == "" {
		cfg.Branch = "release"
	}
	cfg.PathPrefix = strings.Trim(strings.TrimSpace(cfg.PathPrefix), "/")
	if cfg.PathPrefix != "" {
		cleaned, err := CleanGeoRelPath(cfg.PathPrefix)
		if err != nil {
			return cfg, fmt.Errorf("%w: invalid path_prefix: %v", ErrInvalid, err)
		}
		cfg.PathPrefix = cleaned
	}
	cfg.MirrorBaseURL = strings.TrimRight(strings.TrimSpace(cfg.MirrorBaseURL), "/")
	if cfg.MirrorBaseURL != "" {
		lower := strings.ToLower(cfg.MirrorBaseURL)
		if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
			return cfg, fmt.Errorf("%w: mirror_base_url must start with http:// or https://", ErrInvalid)
		}
	}
	if cfg.RefreshIntervalHours < 0 {
		cfg.RefreshIntervalHours = 0
	}
	if cfg.RefreshIntervalHours > 720 {
		cfg.RefreshIntervalHours = 720
	}
	return cfg, nil
}

func CleanGeoRelPath(rel string) (string, error) {
	rel = strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	if rel == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, "://") {
		return "", fmt.Errorf("must be relative path")
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", fmt.Errorf("path traversal not allowed")
	}
	return cleaned, nil
}

func CleanGeoRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.Contains(ref, "..") || strings.Contains(ref, "//") {
		return "", fmt.Errorf("invalid git ref %q", ref)
	}
	if !validGeoRefRe.MatchString(ref) {
		return "", fmt.Errorf("invalid git ref %q", ref)
	}
	return ref, nil
}

// WithRef returns a shallow copy of cfg pinned to an immutable Git ref/tag when ref is valid.
func (cfg GeoRepoConfig) WithRef(ref string) GeoRepoConfig {
	cleaned, err := CleanGeoRef(ref)
	if err == nil && cleaned != "" {
		cfg.Branch = cleaned
	}
	return cfg
}

// ResolveGeoAssetURL builds the download URL for a relative path inside the configured GitHub repository.
func ResolveGeoAssetURL(cfg GeoRepoConfig, relPath string) (string, error) {
	if strings.TrimSpace(cfg.Repo) == "" {
		return "", fmt.Errorf("geodata github repository is not configured")
	}
	branch := strings.Trim(strings.TrimSpace(cfg.Branch), "/")
	if branch == "" {
		branch = "release"
	}
	cleaned, err := CleanGeoRelPath(relPath)
	if err != nil {
		return "", err
	}
	fullRel := cleaned
	if prefix := strings.Trim(strings.TrimSpace(cfg.PathPrefix), "/"); prefix != "" {
		fullRel = prefix + "/" + cleaned
	}
	mirror := strings.TrimRight(strings.TrimSpace(cfg.MirrorBaseURL), "/")
	if mirror == "" {
		return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", cfg.Repo, branch, fullRel), nil
	}
	if strings.Contains(mirror, "{repo}") || strings.Contains(mirror, "{branch}") || strings.Contains(mirror, "{path}") {
		r := strings.NewReplacer("{repo}", cfg.Repo, "{branch}", branch, "{path}", fullRel)
		return r.Replace(mirror), nil
	}
	lower := strings.ToLower(mirror)
	if strings.Contains(lower, "jsdelivr.net/gh") {
		return fmt.Sprintf("%s/%s@%s/%s", mirror, cfg.Repo, branch, fullRel), nil
	}
	if strings.Contains(lower, "raw.githubusercontent.com") {
		return fmt.Sprintf("%s/%s/%s/%s", mirror, cfg.Repo, branch, fullRel), nil
	}
	// Generic reverse proxy prefix pointing at the release branch root (or GitHub raw proxy).
	return fmt.Sprintf("%s/%s", mirror, fullRel), nil
}

// ResolveGeoBaseURL returns the base URL prefix (without trailing slash) for the configured repo.
func ResolveGeoBaseURL(cfg GeoRepoConfig) string {
	u, err := ResolveGeoAssetURL(cfg, "manifest.json")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(u, "/manifest.json")
}

func (s *Store) GeoRepoConfig() GeoRepoConfig {
	def := GeoRepoConfig{Branch: "release", RefreshIntervalHours: 24}
	raw, err := s.GetSetting(SettingGeoRepoConfig)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var cfg GeoRepoConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return def
	}
	if cfg.Branch == "" {
		cfg.Branch = "release"
	}
	return cfg
}

func (s *Store) SetGeoRepoConfig(cfg GeoRepoConfig) (GeoRepoConfig, error) {
	cleaned, err := NormalizeGeoRepoConfig(cfg)
	if err != nil {
		return cleaned, err
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return cleaned, err
	}
	if err := s.SetSetting(SettingGeoRepoConfig, string(raw)); err != nil {
		return cleaned, err
	}
	return cleaned, nil
}

func (s *Store) GeoRepoState() GeoRepoState {
	raw, err := s.GetSetting(SettingGeoRepoState)
	if err != nil || strings.TrimSpace(raw) == "" {
		return GeoRepoState{}
	}
	var st GeoRepoState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return GeoRepoState{}
	}
	if st.Manifest != nil {
		if st.Manifest.Rules.Geosite == nil {
			st.Manifest.Rules.Geosite = []GeoManifestRuleEntry{}
		}
		if st.Manifest.Rules.GeoIP == nil {
			st.Manifest.Rules.GeoIP = []GeoManifestRuleEntry{}
		}
	}
	return st
}

func (s *Store) SetGeoRepoState(state GeoRepoState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.SetSetting(SettingGeoRepoState, string(raw))
}

// FindManifestRule looks up a rule entry by kind ("geosite"/"geoip") and code in the cached manifest.
func (m *GeoManifest) FindRule(kind, code string) (*GeoManifestRuleEntry, bool) {
	if m == nil {
		return nil, false
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	code = strings.ToLower(strings.TrimSpace(code))
	var list []GeoManifestRuleEntry
	switch kind {
	case "geosite":
		list = m.Rules.Geosite
	case "geoip":
		list = m.Rules.GeoIP
	default:
		return nil, false
	}
	for i := range list {
		if strings.ToLower(list[i].Code) == code {
			return &list[i], true
		}
	}
	return nil, false
}

// ResolveSRSAsset returns the strict single-repo download URL and optional sha256/version
// for a given kind ("geosite"/"geoip") and code. Never falls back to any third-party upstream.
func (s *Store) ResolveSRSAsset(kind, code string) (assetURL, sha256Hex, version string, err error) {
	cfg := s.GeoRepoConfig()
	if strings.TrimSpace(cfg.Repo) == "" {
		return "", "", "", fmt.Errorf("geodata github repository is not configured")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	code = strings.ToLower(strings.TrimSpace(code))
	if (kind != "geosite" && kind != "geoip") || !validGeoCodeRe.MatchString(code) {
		return "", "", "", fmt.Errorf("invalid geo rule %s:%s", kind, code)
	}
	rel := fmt.Sprintf("srs/%s/%s.srs", kind, code)
	state := s.GeoRepoState()
	assetCfg := cfg
	if state.Manifest != nil {
		version = state.Manifest.Version
		assetCfg = cfg.WithRef(state.Manifest.Ref)
		if entry, ok := state.Manifest.FindRule(kind, code); ok && entry.SRS != nil && entry.SRS.Path != "" {
			rel = entry.SRS.Path
			sha256Hex = entry.SRS.SHA256
		}
	}
	u, err := ResolveGeoAssetURL(assetCfg, rel)
	if err != nil {
		return "", "", "", err
	}
	return u, sha256Hex, version, nil
}

// BuildGeoRepoSnapshot creates the compact repo specification embedded in applyConfig snapshots.
func (s *Store) BuildGeoRepoSnapshot(routes []models.Route) *GeoRepoSnapshot {
	cfg := s.GeoRepoConfig()
	if strings.TrimSpace(cfg.Repo) == "" {
		return nil
	}
	state := s.GeoRepoState()
	assetCfg := cfg
	if state.Manifest != nil {
		assetCfg = cfg.WithRef(state.Manifest.Ref)
	}
	baseURL := ResolveGeoBaseURL(assetCfg)
	if baseURL == "" {
		return nil
	}
	snap := &GeoRepoSnapshot{
		Repo:       assetCfg.Repo,
		Branch:     assetCfg.Branch,
		BaseURL:    baseURL,
		DatURLs:    map[string]string{},
		DatSHA256:  map[string]string{},
		SRSBaseURL: baseURL + "/srs",
		SRSURLs:    map[string]string{},
		SRSSHA256:  map[string]string{},
	}
	geositeDatRel := "dat/geosite.dat"
	geoipDatRel := "dat/geoip.dat"
	if state.Manifest != nil {
		snap.Version = state.Manifest.Version
		if state.Manifest.Dat.Geosite != nil && state.Manifest.Dat.Geosite.Path != "" {
			geositeDatRel = state.Manifest.Dat.Geosite.Path
			if state.Manifest.Dat.Geosite.SHA256 != "" {
				snap.DatSHA256["geosite.dat"] = state.Manifest.Dat.Geosite.SHA256
			}
		}
		if state.Manifest.Dat.GeoIP != nil && state.Manifest.Dat.GeoIP.Path != "" {
			geoipDatRel = state.Manifest.Dat.GeoIP.Path
			if state.Manifest.Dat.GeoIP.SHA256 != "" {
				snap.DatSHA256["geoip.dat"] = state.Manifest.Dat.GeoIP.SHA256
			}
		}
	}
	if u, err := ResolveGeoAssetURL(assetCfg, geositeDatRel); err == nil {
		snap.DatURLs["geosite.dat"] = u
	}
	if u, err := ResolveGeoAssetURL(assetCfg, geoipDatRel); err == nil {
		snap.DatURLs["geoip.dat"] = u
	}

	// Include exact URL + SHA256 for every geosite/geoip rule referenced by enabled routes.
	geositeCodes, geoipCodes := collectGeoCodesFromRoutes(routes)
	addRule := func(kind, code string) {
		rel := fmt.Sprintf("srs/%s/%s.srs", kind, code)
		sha := ""
		if state.Manifest != nil {
			if entry, ok := state.Manifest.FindRule(kind, code); ok && entry.SRS != nil {
				if entry.SRS.Path != "" {
					rel = entry.SRS.Path
				}
				sha = entry.SRS.SHA256
			}
		}
		if u, err := ResolveGeoAssetURL(assetCfg, rel); err == nil {
			key := kind + ":" + code
			snap.SRSURLs[key] = u
			if sha != "" {
				snap.SRSSHA256[key] = sha
			}
		}
	}
	for _, code := range geositeCodes {
		addRule("geosite", code)
	}
	for _, code := range geoipCodes {
		addRule("geoip", code)
	}
	return snap
}

func collectGeoCodesFromRoutes(routes []models.Route) (geosite, geoip []string) {
	seenSite := map[string]struct{}{}
	seenIP := map[string]struct{}{}
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		var body struct {
			Domain string `json:"domain"`
			IP     string `json:"ip"`
		}
		if err := json.Unmarshal([]byte(r.RuleJSON), &body); err != nil {
			continue
		}
		for _, tok := range splitGeoRuleTokens(body.Domain) {
			if strings.HasPrefix(tok, "geosite:") {
				code := strings.TrimPrefix(tok, "geosite:")
				if validGeoCodeRe.MatchString(code) {
					if _, ok := seenSite[code]; !ok {
						seenSite[code] = struct{}{}
						geosite = append(geosite, code)
					}
				}
			}
		}
		for _, tok := range splitGeoRuleTokens(body.IP) {
			if strings.HasPrefix(tok, "geoip:") {
				code := strings.TrimPrefix(tok, "geoip:")
				if validGeoCodeRe.MatchString(code) {
					if _, ok := seenIP[code]; !ok {
						seenIP[code] = struct{}{}
						geoip = append(geoip, code)
					}
				}
			}
		}
	}
	return geosite, geoip
}

func splitGeoRuleTokens(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
