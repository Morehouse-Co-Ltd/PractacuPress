package themes

import (
	"bytes"
	"encoding/json"
	"fmt"
	htmlpkg "html"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// PageKind is the renderer's classification of a themed page.
type PageKind string

const (
	PageKindHome        PageKind = "home"
	PageKindArticle     PageKind = "article"
	PageKindArticleEdit PageKind = "article_edit"
	PageKindCustom      PageKind = "page"
	PageKindExtra       PageKind = "extra"
	PageKindTemplate    PageKind = "template"
)

// PageRef selects one page of a package.
type PageRef struct {
	Kind  PageKind
	Key   string
	Title string
	Slug  string
	URL   string
}

// Article is the article projection injected into article.html.
type Article struct {
	ID           string
	Slug         string
	Title        string
	Summary      string
	RenderedHTML string
	AuthorName   string
	PublishedAt  time.Time
	CoverURL     string
	Tags         []string
}

// UserInfo is the visitor projection exposed to the boot data. It never carries
// an access token, email or session identifier.
type UserInfo struct {
	Authenticated bool
	Name          string
	Role          string
}

// RenderInput is everything the renderer needs. Source is the page file, already
// bound by the caller.
type RenderInput struct {
	Source    []byte
	Theme     InstalledTheme
	Page      PageRef
	Site      SiteInfo
	Design    Design
	Article   *Article
	User      UserInfo
	EditorURL string
	Now       time.Time
	// Edits are the site's saved page overrides. Components resolves the declared
	// component partials those overrides may insert.
	Edits      []EditOp
	Components ComponentLoader
	// PreviewTheme is set when the page is rendered for the theme picker instead
	// of the site's active theme.
	PreviewTheme bool
}

// Render parses one theme page and injects the host owned regions, metadata,
// settings and boot data.
func Render(input RenderInput) ([]byte, error) {
	if len(bytes.TrimSpace(input.Source)) == 0 {
		return nil, fmt.Errorf("themes: page source is empty")
	}
	if input.Now.IsZero() {
		input.Now = time.Now().UTC()
	}
	document, err := xhtml.Parse(bytes.NewReader(input.Source))
	if err != nil {
		return nil, fmt.Errorf("themes: parse page: %w", err)
	}

	// Page overrides run before host injection: the builder targets only theme
	// markup, never a zone the server fills.
	ApplyEdits(document, input.Edits, input.Components)
	applySettings(document, input.Design)
	injectZones(document, input)
	injectHead(document, input)
	injectBootData(document, input)

	var out bytes.Buffer
	if err := xhtml.Render(&out, document); err != nil {
		return nil, fmt.Errorf("themes: render page: %w", err)
	}
	return out.Bytes(), nil
}

// RenderFragment renders a standalone component or partial (used by the page
// builder preview and component insertion).
func RenderFragment(source string) ([]*xhtml.Node, error) {
	context := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(source), context)
	if err != nil {
		return nil, fmt.Errorf("themes: parse fragment: %w", err)
	}
	return nodes, nil
}

// --- settings --------------------------------------------------------------

// applySettings replaces text or attributes marked with data-pp-setting. A
// setting with no saved value keeps whatever default markup the theme wrote.
func applySettings(document *xhtml.Node, design Design) {
	walk(document, func(node *xhtml.Node) {
		if node.Type != xhtml.ElementNode {
			return
		}
		key := nodeAttribute(node, "data-pp-setting")
		if key == "" {
			return
		}
		tab, field, ok := strings.Cut(key, ".")
		if !ok || tab == "" || field == "" {
			return
		}
		value, ok := design.Setting(tab, field)
		if !ok {
			return
		}
		text := SettingValue(value)
		if attr := nodeAttribute(node, "data-pp-setting-attr"); attr != "" {
			if attr == "hidden" {
				if text == "true" {
					setAttribute(node, "hidden", "")
				} else {
					removeAttribute(node, "hidden")
				}
				return
			}
			// URL-valued attributes are the one place a saved setting could become
			// an executable sink; apply the same scheme allow-list as page links.
			if attr == "href" || attr == "src" || attr == "poster" {
				if SafeHref(text) == "" {
					return
				}
			}
			setAttribute(node, attr, text)
			return
		}
		replaceWithText(node, text)
	})
}

// --- zones -----------------------------------------------------------------

func injectZones(document *xhtml.Node, input RenderInput) {
	kind := input.Page.Kind
	title := pageTitle(input)
	article := input.Article

	// nav / footer / announce keep theme written markup: the host only fills an
	// empty placeholder. Content bearing zones are authoritative.
	injectEmptyZone(document, "nav", navHTML(input.Design.Chrome))
	injectEmptyZone(document, "footer", footerHTML(input.Design.Chrome, input.Site, input.Now))
	if input.Design.Chrome.Announcement != "" {
		injectEmptyZone(document, "announce", announceHTML(input.Design.Chrome))
	}
	if title != "" {
		injectZone(document, "title", title, true)
	}
	if article != nil {
		if zone := findZone(document, "content"); zone != nil {
			replaceWithHTML(zone, article.RenderedHTML)
		}
		if meta := articleMetaHTML(*article); meta != "" {
			injectZone(document, "meta", meta, true)
		}
	}
	if kind == PageKindArticleEdit && input.EditorURL != "" {
		injectZone(document, "editor", editorHTML(input.EditorURL), true)
	}
}

func injectZone(document *xhtml.Node, name, markup string, replace bool) {
	zone := findZone(document, name)
	if zone == nil {
		return
	}
	if !replace && !isEmptyNode(zone) {
		return
	}
	replaceWithHTML(zone, markup)
}

func injectEmptyZone(document *xhtml.Node, name, markup string) {
	if strings.TrimSpace(markup) == "" {
		return
	}
	injectZone(document, name, markup, false)
}

func findZone(document *xhtml.Node, name string) *xhtml.Node {
	var found *xhtml.Node
	walk(document, func(node *xhtml.Node) {
		if found != nil || node.Type != xhtml.ElementNode {
			return
		}
		if nodeAttribute(node, "data-pp-zone") == name {
			found = node
		}
	})
	return found
}

// --- head ------------------------------------------------------------------

func injectHead(document *xhtml.Node, input RenderInput) {
	root := findElement(document, "html")
	if root != nil && nodeAttribute(root, "lang") == "" {
		setAttribute(root, "lang", input.Design.Language)
	}
	head := findElement(document, "head")
	if head == nil {
		return
	}

	title := documentTitle(input)
	if title != "" {
		if existing := findElement(head, "title"); existing != nil {
			replaceWithText(existing, title)
		} else {
			appendNode(head, textElement("title", title))
		}
	}
	description := documentDescription(input)
	upsertMeta(head, "name", "description", description)
	if canonical := canonicalURL(input); canonical != "" {
		upsertLink(head, "canonical", canonical)
	}
	if !input.Design.SEO.Indexable {
		upsertMeta(head, "name", "robots", "noindex, nofollow")
	}
	upsertMeta(head, "property", "og:title", title)
	upsertMeta(head, "property", "og:description", description)
	upsertMeta(head, "property", "og:site_name", input.Site.Name)
	if article := input.Article; article != nil && article.PublishedAt.IsZero() == false {
		upsertMeta(head, "property", "article:published_time", article.PublishedAt.UTC().Format(time.RFC3339))
	}

	// Host base styles: zone defaults only. A theme may override every rule.
	if !hasAttributeValue(head, "link", "href", BaseCSSPath) {
		link := &xhtml.Node{Type: xhtml.ElementNode, Data: "link", DataAtom: 0}
		setAttribute(link, "rel", "stylesheet")
		setAttribute(link, "href", BaseCSSPath)
		appendNode(head, link)
	}
	if color := strings.TrimSpace(input.Theme.Manifest.PrimaryColor); color != "" {
		style := &xhtml.Node{Type: xhtml.ElementNode, Data: "style", DataAtom: 0}
		appendNode(style, &xhtml.Node{Type: xhtml.TextNode, Data: ":root{--pp-primary:" + color + "}"})
		appendNode(head, style)
	}
	if css := strings.TrimSpace(input.Design.CustomCSS); css != "" {
		style := &xhtml.Node{Type: xhtml.ElementNode, Data: "style", DataAtom: 0}
		setAttribute(style, "id", "pp-site-custom-css")
		appendNode(style, &xhtml.Node{Type: xhtml.TextNode, Data: css})
		appendNode(head, style)
	}
}

// --- boot data -------------------------------------------------------------

type bootData struct {
	Schema   int                       `json:"schema"`
	Theme    bootTheme                 `json:"theme"`
	Site     bootSite                  `json:"site"`
	Page     bootPage                  `json:"page"`
	Article  *bootArticle              `json:"article,omitempty"`
	Nav      []NavItem                 `json:"nav"`
	Footer   bootFooter                `json:"footer"`
	Settings map[string]map[string]any `json:"settings,omitempty"`
	API      bootAPI                   `json:"api"`
	User     bootUser                  `json:"user"`
}

type bootTheme struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PrimaryColor string `json:"primary_color,omitempty"`
	Version      string `json:"version,omitempty"`
}

type bootSite struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Origin      string `json:"origin,omitempty"`
	Language    string `json:"language"`
}

type bootPage struct {
	Kind  string `json:"kind"`
	Key   string `json:"key,omitempty"`
	Title string `json:"title,omitempty"`
	Slug  string `json:"slug,omitempty"`
	URL   string `json:"url,omitempty"`
}

type bootArticle struct {
	ID        string   `json:"id"`
	Slug      string   `json:"slug,omitempty"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary,omitempty"`
	Author    string   `json:"author,omitempty"`
	Published string   `json:"published_at,omitempty"`
	Cover     string   `json:"cover,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

type bootFooter struct {
	BrandName   string         `json:"brand_name"`
	BrandSub    string         `json:"brand_sub,omitempty"`
	Description string         `json:"description,omitempty"`
	Columns     []FooterColumn `json:"columns"`
	Social      []SocialLink   `json:"social,omitempty"`
	Copyright   string         `json:"copyright,omitempty"`
	Note        string         `json:"note,omitempty"`
	ICP         string         `json:"icp,omitempty"`
	Police      string         `json:"police,omitempty"`
	ShowFiling  bool           `json:"show_filing"`
}

type bootAPI struct {
	Base       string `json:"base"`
	CSRFCookie string `json:"csrf_cookie"`
	CSRFHeader string `json:"csrf_header"`
}

type bootUser struct {
	Authenticated bool   `json:"authenticated"`
	Name          string `json:"name,omitempty"`
	Role          string `json:"role,omitempty"`
}

func injectBootData(document *xhtml.Node, input RenderInput) {
	// Never duplicate a boot script a theme already wrote by hand.
	removeExistingBoot(document)

	payload := bootData{
		Schema: SchemaVersion,
		Theme: bootTheme{
			ID:           input.Theme.Manifest.ID,
			Name:         input.Theme.Manifest.Name,
			PrimaryColor: input.Theme.Manifest.PrimaryColor,
			Version:      input.Theme.Manifest.Version,
		},
		Site: bootSite{
			ID:          input.Site.ID,
			Name:        input.Site.Name,
			Description: input.Site.Description,
			Origin:      input.Site.Origin,
			Language:    input.Design.Language,
		},
		Page: bootPage{
			Kind:  string(input.Page.Kind),
			Key:   input.Page.Key,
			Title: pageTitle(input),
			Slug:  input.Page.Slug,
			URL:   input.Page.URL,
		},
		Nav: input.Design.Chrome.Nav,
		Footer: bootFooter{
			BrandName:   input.Design.Chrome.BrandName,
			BrandSub:    input.Design.Chrome.BrandSub,
			Description: input.Design.Chrome.BrandDescription,
			Columns:     input.Design.Chrome.FooterColumns,
			Social:      input.Design.Chrome.Social,
			Copyright:   footerCopyright(input.Design.Chrome, input.Site, input.Now),
			Note:        input.Design.Chrome.FooterNote,
			ICP:         input.Design.Chrome.ICP,
			Police:      input.Design.Chrome.Police,
			ShowFiling:  input.Design.Chrome.ShowFiling,
		},
		Settings: input.Design.Settings,
		API: bootAPI{
			Base:       "/api/v1",
			CSRFCookie: "pp_csrf",
			CSRFHeader: "X-CSRF-Token",
		},
		User: bootUser{
			Authenticated: input.User.Authenticated,
			Name:          input.User.Name,
			Role:          input.User.Role,
		},
	}
	if article := input.Article; article != nil {
		payload.Article = &bootArticle{
			ID:        article.ID,
			Slug:      article.Slug,
			Title:     article.Title,
			Summary:   article.Summary,
			Author:    article.AuthorName,
			Published: article.PublishedAt.UTC().Format(time.RFC3339),
			Cover:     article.CoverURL,
			Tags:      article.Tags,
		}
	}
	if len(payload.Settings) == 0 {
		payload.Settings = nil
	}

	encoded := encodeBootJSON(payload)
	script := &xhtml.Node{Type: xhtml.ElementNode, Data: "script", DataAtom: 0}
	setAttribute(script, "type", "application/json")
	setAttribute(script, "id", "pp-theme-boot")
	appendNode(script, &xhtml.Node{Type: xhtml.TextNode, Data: encoded})

	if body := findElement(document, "body"); body != nil {
		appendNode(body, script)
		return
	}
	appendNode(document, script)
}

// encodeBootJSON keeps "</script>" out of the document: SetEscapeHTML escapes
// every <, > and & inside the JSON string.
func encodeBootJSON(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(true)
	if err := encoder.Encode(value); err != nil {
		return "{}"
	}
	return strings.TrimSpace(buffer.String())
}

func removeExistingBoot(document *xhtml.Node) {
	for _, node := range findAll(document, func(node *xhtml.Node) bool {
		return node.Type == xhtml.ElementNode && nodeAttribute(node, "id") == "pp-theme-boot"
	}) {
		detach(node)
	}
}

// --- titles and metadata ---------------------------------------------------

func pageTitle(input RenderInput) string {
	switch input.Page.Kind {
	case PageKindArticle:
		if input.Article != nil && input.Article.Title != "" {
			return input.Article.Title
		}
		return input.Page.Title
	case PageKindCustom, PageKindTemplate, PageKindExtra:
		if input.Page.Title != "" {
			return input.Page.Title
		}
		return input.Site.Name
	default:
		return input.Site.Name
	}
}

func documentTitle(input RenderInput) string {
	title := pageTitle(input)
	if title == "" {
		return input.Site.Name
	}
	template := strings.TrimSpace(input.Design.SEO.TitleTemplate)
	if template == "" {
		if title == input.Site.Name {
			return input.Site.Name
		}
		return title + " · " + input.Site.Name
	}
	result := strings.ReplaceAll(template, "{title}", title)
	result = strings.ReplaceAll(result, "{site}", input.Site.Name)
	return strings.TrimSpace(result)
}

func documentDescription(input RenderInput) string {
	if input.Article != nil {
		if summary := strings.TrimSpace(input.Article.Summary); summary != "" {
			return summary
		}
	}
	if input.Page.Kind == PageKindCustom || input.Page.Kind == PageKindTemplate || input.Page.Kind == PageKindExtra {
		if page, ok := input.Design.PageBySlug(input.Page.Slug); ok {
			if summary := strings.TrimSpace(page.Summary); summary != "" {
				return summary
			}
		}
	}
	if description := strings.TrimSpace(input.Design.SEO.DefaultDescription); description != "" {
		return description
	}
	return strings.TrimSpace(input.Site.Description)
}

func canonicalURL(input RenderInput) string {
	path := strings.TrimSpace(input.Page.URL)
	if path == "" {
		path = "/"
	}
	if index := strings.IndexAny(path, "?#"); index >= 0 {
		path = path[:index]
	}
	base := strings.TrimRight(strings.TrimSpace(input.Design.SEO.CanonicalBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(input.Site.Origin), "/")
	}
	if base == "" {
		return ""
	}
	return base + path
}

// --- chrome markup ---------------------------------------------------------

func navHTML(chrome Chrome) string {
	if len(chrome.Nav) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(`<nav class="pp-nav" aria-label="主导航"><ul>`)
	for _, item := range chrome.Nav {
		builder.WriteString("<li>")
		if item.Href == "" {
			builder.WriteString(`<span>`)
			builder.WriteString(htmlpkg.EscapeString(item.Label))
			builder.WriteString(`</span>`)
		} else {
			builder.WriteString(`<a href="`)
			builder.WriteString(htmlpkg.EscapeString(item.Href))
			builder.WriteString(`">`)
			builder.WriteString(htmlpkg.EscapeString(item.Label))
			builder.WriteString(`</a>`)
		}
		if len(item.Children) > 0 {
			builder.WriteString("<ul>")
			for _, child := range item.Children {
				builder.WriteString("<li>")
				if child.Href == "" {
					builder.WriteString(`<span>`)
					builder.WriteString(htmlpkg.EscapeString(child.Label))
					builder.WriteString(`</span>`)
				} else {
					builder.WriteString(`<a href="`)
					builder.WriteString(htmlpkg.EscapeString(child.Href))
					builder.WriteString(`">`)
					builder.WriteString(htmlpkg.EscapeString(child.Label))
					builder.WriteString(`</a>`)
				}
				builder.WriteString("</li>")
			}
			builder.WriteString("</ul>")
		}
		builder.WriteString("</li>")
	}
	builder.WriteString("</ul></nav>")
	return builder.String()
}

func footerHTML(chrome Chrome, site SiteInfo, now time.Time) string {
	var builder strings.Builder
	builder.WriteString(`<div class="pp-footer">`)
	builder.WriteString(`<div class="pp-footer-brand">`)
	builder.WriteString(`<strong>`)
	builder.WriteString(htmlpkg.EscapeString(chrome.BrandName))
	builder.WriteString(`</strong>`)
	if chrome.BrandSub != "" {
		builder.WriteString(`<span class="pp-footer-sub">`)
		builder.WriteString(htmlpkg.EscapeString(chrome.BrandSub))
		builder.WriteString(`</span>`)
	}
	if chrome.BrandDescription != "" {
		builder.WriteString(`<p>`)
		builder.WriteString(htmlpkg.EscapeString(chrome.BrandDescription))
		builder.WriteString(`</p>`)
	}
	builder.WriteString(`</div>`)

	if len(chrome.FooterColumns) > 0 {
		builder.WriteString(`<div class="pp-footer-columns">`)
		for _, column := range chrome.FooterColumns {
			builder.WriteString(`<div class="pp-footer-column"><h4>`)
			builder.WriteString(htmlpkg.EscapeString(column.Title))
			builder.WriteString(`</h4><ul>`)
			for _, link := range column.Links {
				builder.WriteString("<li>")
				if link.Href == "" {
					builder.WriteString(htmlpkg.EscapeString(link.Label))
				} else {
					builder.WriteString(`<a href="`)
					builder.WriteString(htmlpkg.EscapeString(link.Href))
					builder.WriteString(`">`)
					builder.WriteString(htmlpkg.EscapeString(link.Label))
					builder.WriteString(`</a>`)
				}
				builder.WriteString("</li>")
			}
			builder.WriteString(`</ul></div>`)
		}
		builder.WriteString(`</div>`)
	}

	if len(chrome.Social) > 0 {
		builder.WriteString(`<ul class="pp-footer-social">`)
		for _, link := range chrome.Social {
			builder.WriteString(`<li><a href="`)
			builder.WriteString(htmlpkg.EscapeString(link.Href))
			builder.WriteString(`">`)
			builder.WriteString(htmlpkg.EscapeString(link.Label))
			builder.WriteString(`</a></li>`)
		}
		builder.WriteString(`</ul>`)
	}

	builder.WriteString(`<div class="pp-footer-bottom"><span>`)
	builder.WriteString(htmlpkg.EscapeString(footerCopyright(chrome, site, now)))
	builder.WriteString(`</span><span class="pp-footer-legal">`)
	if chrome.ShowFiling {
		if chrome.ICP != "" {
			builder.WriteString(htmlpkg.EscapeString(chrome.ICP))
			builder.WriteString(" ")
		}
		if chrome.Police != "" {
			builder.WriteString(htmlpkg.EscapeString(chrome.Police))
			builder.WriteString(" ")
		}
	}
	if chrome.FooterNote != "" {
		builder.WriteString(htmlpkg.EscapeString(chrome.FooterNote))
	}
	builder.WriteString(`</span></div></div>`)
	return builder.String()
}

func footerCopyright(chrome Chrome, site SiteInfo, now time.Time) string {
	text := strings.TrimSpace(chrome.FooterText)
	if text == "" {
		return fmt.Sprintf("© %d %s", now.UTC().Year(), site.Name)
	}
	text = strings.ReplaceAll(text, "{year}", fmt.Sprintf("%d", now.UTC().Year()))
	text = strings.ReplaceAll(text, "{site}", site.Name)
	return text
}

func announceHTML(chrome Chrome) string {
	var builder strings.Builder
	builder.WriteString(`<div class="pp-announce" role="status"><p>`)
	if chrome.AnnouncementHref != "" {
		builder.WriteString(`<a href="`)
		builder.WriteString(htmlpkg.EscapeString(chrome.AnnouncementHref))
		builder.WriteString(`">`)
		builder.WriteString(htmlpkg.EscapeString(chrome.Announcement))
		builder.WriteString(`</a>`)
	} else {
		builder.WriteString(htmlpkg.EscapeString(chrome.Announcement))
	}
	builder.WriteString(`</p></div>`)
	return builder.String()
}

func articleMetaHTML(article Article) string {
	var parts []string
	if !article.PublishedAt.IsZero() {
		parts = append(parts, `<time datetime="`+article.PublishedAt.UTC().Format(time.RFC3339)+`">`+
			htmlpkg.EscapeString(article.PublishedAt.UTC().Format("2006-01-02"))+`</time>`)
	}
	if article.AuthorName != "" {
		parts = append(parts, `<span class="pp-meta-author">`+htmlpkg.EscapeString(article.AuthorName)+`</span>`)
	}
	for _, tag := range article.Tags {
		if strings.TrimSpace(tag) == "" {
			continue
		}
		parts = append(parts, `<span class="pp-tag">`+htmlpkg.EscapeString(tag)+`</span>`)
	}
	if len(parts) == 0 {
		return ""
	}
	return `<div class="pp-meta">` + strings.Join(parts, "") + `</div>`
}

func editorHTML(url string) string {
	return `<iframe class="pp-editor-frame" src="` + htmlpkg.EscapeString(url) +
		`" title="编辑器" loading="lazy"></iframe>`
}

// --- DOM helpers -----------------------------------------------------------

func walk(node *xhtml.Node, visit func(*xhtml.Node)) {
	if node == nil {
		return
	}
	visit(node)
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		walk(child, visit)
		child = next
	}
}

func findElement(root *xhtml.Node, name string) *xhtml.Node {
	var found *xhtml.Node
	walk(root, func(node *xhtml.Node) {
		if found == nil && node.Type == xhtml.ElementNode && node.Data == name {
			found = node
		}
	})
	return found
}

func findAll(root *xhtml.Node, match func(*xhtml.Node) bool) []*xhtml.Node {
	var found []*xhtml.Node
	walk(root, func(node *xhtml.Node) {
		if match(node) {
			found = append(found, node)
		}
	})
	return found
}

func nodeAttribute(node *xhtml.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func setAttribute(node *xhtml.Node, name, value string) {
	for index := range node.Attr {
		if node.Attr[index].Key == name {
			node.Attr[index].Val = value
			return
		}
	}
	node.Attr = append(node.Attr, xhtml.Attribute{Key: name, Val: value})
}

func removeAttribute(node *xhtml.Node, name string) {
	kept := node.Attr[:0]
	for _, attr := range node.Attr {
		if attr.Key != name {
			kept = append(kept, attr)
		}
	}
	node.Attr = kept
}

func hasAttributeValue(root *xhtml.Node, element, attribute, value string) bool {
	return len(findAll(root, func(node *xhtml.Node) bool {
		return node.Type == xhtml.ElementNode && node.Data == element &&
			nodeAttribute(node, attribute) == value
	})) > 0
}

func replaceWithText(node *xhtml.Node, text string) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		detach(child)
		child = next
	}
	appendNode(node, &xhtml.Node{Type: xhtml.TextNode, Data: text})
}

func replaceWithHTML(node *xhtml.Node, markup string) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		detach(child)
		child = next
	}
	if strings.TrimSpace(markup) == "" {
		return
	}
	fragment, err := RenderFragment(markup)
	if err != nil {
		// Injected markup is generated or already sanitized; a parse failure must
		// not leave the zone with a half detached tree, so fall back to text.
		replaceWithText(node, markup)
		return
	}
	for _, child := range fragment {
		appendNode(node, child)
	}
}

func appendNode(parent, child *xhtml.Node) {
	detach(child)
	parent.AppendChild(child)
}

func detach(node *xhtml.Node) {
	if node == nil || node.Parent == nil {
		return
	}
	node.Parent.RemoveChild(node)
}

func isEmptyNode(node *xhtml.Node) bool {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode {
			return false
		}
		if child.Type == xhtml.TextNode && strings.TrimSpace(child.Data) != "" {
			return false
		}
	}
	return true
}

func textElement(name, text string) *xhtml.Node {
	node := &xhtml.Node{Type: xhtml.ElementNode, Data: name, DataAtom: 0}
	appendNode(node, &xhtml.Node{Type: xhtml.TextNode, Data: text})
	return node
}

func upsertMeta(head *xhtml.Node, key, value, content string) {
	if content == "" {
		return
	}
	matches := findAll(head, func(node *xhtml.Node) bool {
		return node.Type == xhtml.ElementNode && node.Data == "meta" && nodeAttribute(node, key) == value
	})
	if len(matches) > 0 {
		setAttribute(matches[0], "content", content)
		return
	}
	meta := &xhtml.Node{Type: xhtml.ElementNode, Data: "meta", DataAtom: 0}
	setAttribute(meta, key, value)
	setAttribute(meta, "content", content)
	appendNode(head, meta)
}

func upsertLink(head *xhtml.Node, rel, href string) {
	if href == "" {
		return
	}
	matches := findAll(head, func(node *xhtml.Node) bool {
		return node.Type == xhtml.ElementNode && node.Data == "link" && nodeAttribute(node, "rel") == rel
	})
	if len(matches) > 0 {
		setAttribute(matches[0], "href", href)
		return
	}
	link := &xhtml.Node{Type: xhtml.ElementNode, Data: "link", DataAtom: 0}
	setAttribute(link, "rel", rel)
	setAttribute(link, "href", href)
	appendNode(head, link)
}
