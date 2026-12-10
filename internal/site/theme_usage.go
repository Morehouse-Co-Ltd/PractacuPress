package site

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
)

// SitesUsingTheme returns the ids of the sites whose saved design document selects
// themeID as its active theme.
//
// The document is opaque to this module, so the lookup decodes only the one field
// it needs. An unreadable document is skipped rather than reported: it is already
// broken for rendering, and a theme deletion must not become impossible because
// one stored design is corrupt.
func (s *Service) SitesUsingTheme(ctx context.Context, themeID string) ([]string, error) {
	themeID = strings.TrimSpace(themeID)
	if themeID == "" {
		return nil, nil
	}
	documents, err := s.repo.ListCustomizations(ctx)
	if err != nil {
		return nil, err
	}
	sites := make([]string, 0, 2)
	for siteID, document := range documents {
		var decoded struct {
			ActiveTheme string `json:"active_theme"`
		}
		if json.Unmarshal(document, &decoded) != nil {
			continue
		}
		if decoded.ActiveTheme == themeID {
			sites = append(sites, siteID)
		}
	}
	sort.Strings(sites)
	return sites, nil
}
