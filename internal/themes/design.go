package themes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SiteInfo is the projection of the resolved site a theme page renders.
type SiteInfo struct {
	ID          string
	Name        string
	Description string
	Origin      string
}

// NavItem is one top-level navigation tab, with optional children.
type NavItem struct {
	Label    string    `json:"label"`
	Href     string    `json:"href"`
	Children []NavItem `json:"children,omitempty"`
}

// FooterLink is one footer entry.
type FooterLink struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// FooterColumn is one footer column.
type FooterColumn struct {
	Title string       `json:"title"`
	Links []FooterLink `json:"links"`
}

// SocialLink is one shortcut link rendered in the footer.
type SocialLink struct {
	Label    string `json:"label"`
	Href     string `json:"href"`
	Platform string `json:"platform,omitempty"`
}

// Chrome is the server side projection of the site's navigation, footer and
// announcement settings. It is what the renderer injects into theme zones; the
// theme never receives the raw design document.
type Chrome struct {
	BrandName        string
	BrandSub         string
	BrandDescription string
	Nav              []NavItem
	FooterColumns    []FooterColumn
	Social           []SocialLink
	Announcement     string
	AnnouncementHref string
	FooterText       string
	FooterNote       string
	ICP              string
	Police           string
	ShowFiling       bool
}

// DesignPage is one custom page from the design document.
type DesignPage struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Summary       string `json:"summary"`
	Status        string `json:"status"`
	ShowInNav     bool   `json:"show_in_nav"`
	CreatedAt     string `json:"created_at"`
	ThemeTemplate string `json:"theme_template"`
}

// SEO is the part of the design that reaches the document head.
type SEO struct {
	TitleTemplate      string
	DefaultDescription string
	ShareImage         string
	CanonicalBase      string
	Indexable          bool
}

// Design is the server side view of the site design document needed to render a
// theme page. It is built defensively: a corrupt document yields defaults, never
// an error, because a theme page must not take the public site offline.
type Design struct {
	Language  string
	Chrome    Chrome
	Pages     []DesignPage
	Settings  map[string]map[string]any
	Edits     json.RawMessage
	SEO       SEO
	CustomCSS string
}

type designDocument struct {
	Language string `json:"language"`
	Layout   struct {
		BrandSub         string          `json:"brand_sub"`
		NavTabs          json.RawMessage `json:"nav_tabs"`
		FooterColumns    []FooterColumn  `json:"footer_columns"`
		SocialLinks      []SocialLink    `json:"social_links"`
		Announcement     string          `json:"announcement"`
		AnnouncementLink string          `json:"announcement_link"`
		FooterText       string          `json:"footer_text"`
		FooterNote       string          `json:"footer_note"`
		FooterBrandName  string          `json:"footer_brand_name"`
		FooterBrandSub   string          `json:"footer_brand_sub"`
		FooterBrandDesc  string          `json:"footer_brand_desc"`
		ICP              string          `json:"icp"`
		Police           string          `json:"police"`
		ShowFiling       *bool           `json:"show_filing"`
		ShowArticles     bool            `json:"show_articles"`
		ShowPosts        bool            `json:"show_posts"`
		ShowSearch       bool            `json:"show_search"`
	} `json:"layout"`
	Pages         []DesignPage                         `json:"pages"`
	Extensions    map[string]bool                      `json:"extensions"`
	ThemeSettings map[string]map[string]map[string]any `json:"theme_settings"`
	ThemeEdits    map[string]json.RawMessage           `json:"theme_edits"`
	SEO           struct {
		TitleTemplate      string `json:"title_template"`
		DefaultDescription string `json:"default_description"`
		ShareImage         string `json:"share_image"`
		CanonicalBase      string `json:"canonical_base"`
		Indexable          *bool  `json:"indexable"`
	} `json:"seo"`
	CustomCSS string `json:"custom_css"`
}

// ParseDesign decodes the site design document into the renderer's view.
// themeID selects the theme settings and page edits that belong to the active
// package.
func ParseDesign(document []byte, site SiteInfo, themeID string) Design {
	design := Design{
		Language: "zh-CN",
		SEO:      SEO{Indexable: true},
	}
	if len(bytes.TrimSpace(document)) > 0 {
		var decoded designDocument
		if err := json.Unmarshal(document, &decoded); err == nil {
			design.apply(decoded, site, themeID)
			return design
		}
	}
	design.apply(designDocument{}, site, themeID)
	return design
}

func (d *Design) apply(decoded designDocument, site SiteInfo, themeID string) {
	if decoded.Language == "en" || decoded.Language == "zh-CN" {
		d.Language = decoded.Language
	}
	if decoded.Pages != nil {
		d.Pages = decoded.Pages
	}
	if decoded.SEO.Indexable != nil {
		d.SEO.Indexable = *decoded.SEO.Indexable
	}
	d.SEO.TitleTemplate = strings.TrimSpace(decoded.SEO.TitleTemplate)
	d.SEO.DefaultDescription = strings.TrimSpace(decoded.SEO.DefaultDescription)
	d.SEO.ShareImage = strings.TrimSpace(decoded.SEO.ShareImage)
	d.SEO.CanonicalBase = strings.TrimSpace(decoded.SEO.CanonicalBase)
	d.CustomCSS = decoded.CustomCSS
	if themeSettings, ok := decoded.ThemeSettings[themeID]; ok {
		d.Settings = themeSettings
	}
	d.Edits = decoded.ThemeEdits[themeID]

	chrome := Chrome{
		BrandName:        site.Name,
		BrandSub:         strings.TrimSpace(decoded.Layout.BrandSub),
		BrandDescription: site.Description,
		Announcement:     strings.TrimSpace(decoded.Layout.Announcement),
		AnnouncementHref: SafeHref(decoded.Layout.AnnouncementLink),
		FooterText:       strings.TrimSpace(decoded.Layout.FooterText),
		FooterNote:       strings.TrimSpace(decoded.Layout.FooterNote),
		ICP:              strings.TrimSpace(decoded.Layout.ICP),
		Police:           strings.TrimSpace(decoded.Layout.Police),
	}
	if decoded.Layout.ShowFiling != nil {
		chrome.ShowFiling = *decoded.Layout.ShowFiling
	}
	if name := strings.TrimSpace(decoded.Layout.FooterBrandName); name != "" {
		chrome.BrandName = name
	}
	if sub := strings.TrimSpace(decoded.Layout.FooterBrandSub); sub != "" {
		chrome.BrandSub = sub
	}
	if description := strings.TrimSpace(decoded.Layout.FooterBrandDesc); description != "" {
		chrome.BrandDescription = description
	}
	for _, column := range decoded.Layout.FooterColumns {
		item := FooterColumn{Title: strings.TrimSpace(column.Title)}
		for _, link := range column.Links {
			href := SafeHref(link.Href)
			if strings.TrimSpace(link.Label) == "" {
				continue
			}
			item.Links = append(item.Links, FooterLink{Label: strings.TrimSpace(link.Label), Href: href})
		}
		chrome.FooterColumns = append(chrome.FooterColumns, item)
	}
	for _, link := range decoded.Layout.SocialLinks {
		href := SafeHref(link.Href)
		if href == "" || strings.TrimSpace(link.Label) == "" {
			continue
		}
		chrome.Social = append(chrome.Social, SocialLink{
			Label: strings.TrimSpace(link.Label), Href: href, Platform: link.Platform,
		})
	}
	// The announcement bar is an extension switch. Absent means the shipped
	// default, which is on; explicitly false hides it.
	if enabled, configured := decoded.Extensions["announcement"]; configured && !enabled {
		chrome.Announcement = ""
	}
	chrome.Nav = buildNav(decoded, site, d.Language)
	d.Chrome = chrome
}

// buildNav returns the configured tabs, or the documented automatic set.
func buildNav(decoded designDocument, site SiteInfo, language string) []NavItem {
	if len(bytes.TrimSpace(decoded.Layout.NavTabs)) > 0 && string(bytes.TrimSpace(decoded.Layout.NavTabs)) != "null" {
		var tabs []NavItem
		if err := json.Unmarshal(decoded.Layout.NavTabs, &tabs); err == nil {
			out := make([]NavItem, 0, len(tabs))
			for _, tab := range tabs {
				item := NavItem{Label: strings.TrimSpace(tab.Label), Href: SafeHref(tab.Href)}
				for _, child := range tab.Children {
					if strings.TrimSpace(child.Label) == "" {
						continue
					}
					item.Children = append(item.Children, NavItem{
						Label: strings.TrimSpace(child.Label), Href: SafeHref(child.Href),
					})
				}
				if item.Label != "" {
					out = append(out, item)
				}
			}
			return out
		}
	}

	home := "首页"
	articles := "文章"
	postsLabel := "随笔"
	search := "搜索"
	if language == "en" {
		home, articles, search, postsLabel = "Home", "Articles", "Search", "Posts"
	}
	nav := []NavItem{{Label: home, Href: "/"}}
	pages := make([]DesignPage, 0, len(decoded.Pages))
	for _, page := range decoded.Pages {
		if page.Status == "published" && page.ShowInNav && strings.TrimSpace(page.Slug) != "" {
			pages = append(pages, page)
		}
	}
	sort.SliceStable(pages, func(a, b int) bool { return pages[a].CreatedAt < pages[b].CreatedAt })
	for index, page := range pages {
		if index >= 3 {
			break
		}
		nav = append(nav, NavItem{Label: strings.TrimSpace(page.Title), Href: "/" + url.PathEscape(page.Slug)})
	}
	if decoded.Layout.ShowArticles {
		nav = append(nav, NavItem{Label: articles, Href: "/articles"})
	}
	if decoded.Layout.ShowPosts {
		nav = append(nav, NavItem{Label: postsLabel, Href: "/posts"})
	}
	if decoded.Layout.ShowSearch {
		nav = append(nav, NavItem{Label: search, Href: "/search"})
	}
	return nav
}

// Setting returns one saved theme setting value.
func (d Design) Setting(tab, key string) (any, bool) {
	fields, ok := d.Settings[tab]
	if !ok {
		return nil, false
	}
	value, ok := fields[key]
	return value, ok
}

// PageBySlug finds one custom page of the design document.
func (d Design) PageBySlug(slug string) (DesignPage, bool) {
	for _, page := range d.Pages {
		if page.Slug == slug {
			return page, true
		}
	}
	return DesignPage{}, false
}

// PageByID finds one custom page by id.
func (d Design) PageByID(id string) (DesignPage, bool) {
	for _, page := range d.Pages {
		if page.ID == id {
			return page, true
		}
	}
	return DesignPage{}, false
}

// SafeHref keeps a link inside the schemes a content page may use. Everything
// else is dropped instead of rendered, so a stored design cannot inject a
// javascript: URL into an href.
func SafeHref(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 2000 {
		return ""
	}
	if strings.HasPrefix(value, "#") {
		return value
	}
	if strings.HasPrefix(value, "/") {
		if strings.HasPrefix(value, "//") || strings.ContainsAny(value, "\x00\r\n\t") {
			return ""
		}
		return value
	}
	lower := strings.ToLower(value)
	for _, prefix := range []string{"http://", "https://", "mailto:", "tel:"} {
		if strings.HasPrefix(lower, prefix) {
			return value
		}
	}
	return ""
}

// SettingValue renders one setting value as display text.
func SettingValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

// FooterYear is the year the copyright line reports.
func FooterYear(now time.Time) string {
	return strconv.Itoa(now.UTC().Year())
}
