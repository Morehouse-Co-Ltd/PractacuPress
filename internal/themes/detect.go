package themes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	pathpkg "path"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Inspection is what the page builder receives for one theme page. Components and
// fields are derived from the page source, never from the rendered page: the
// host-owned zones are excluded.
type Inspection struct {
	Theme      string             `json:"theme"`
	Page       string             `json:"page"`
	Supported  bool               `json:"supported"`
	Reason     string             `json:"reason,omitempty"`
	Components []InspectComponent `json:"components"`
	Zones      []string           `json:"zones,omitempty"`
	PageBytes  int                `json:"page_bytes"`
	SourceHash string             `json:"source_hash,omitempty"`
}

// InspectComponent is one detected section of the page.
type InspectComponent struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Target   string             `json:"target"`
	Fields   []InspectField     `json:"fields"`
	Children []InspectComponent `json:"children,omitempty"`
}

// InspectField is one editable value inside a component.
type InspectField struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Type   string `json:"type"`
	Value  string `json:"value"`
	Target string `json:"target"`
	Attr   string `json:"attr,omitempty"`
}

const (
	InspectionNoHTMLPage   = "no_html_page"
	InspectionParseFailed  = "parse_failed"
	InspectionNoComponents = "no_components"
	InspectionTooComplex   = "too_complex"

	maxInspectComponents = 200
	maxInspectFields     = 50
	maxInspectDepth      = 12
	maxInspectValue      = 4000
)

// Inspect parses one page source and returns the editable structure.
func Inspect(source []byte, themeID, pageKey string) Inspection {
	inspection := Inspection{Theme: themeID, Page: pageKey, PageBytes: len(source)}
	sum := sha256.Sum256(source)
	inspection.SourceHash = hex.EncodeToString(sum[:])
	if len(bytes.TrimSpace(source)) == 0 {
		inspection.Reason = InspectionNoHTMLPage
		return inspection
	}
	document, err := xhtml.Parse(bytes.NewReader(source))
	if err != nil {
		inspection.Reason = InspectionParseFailed
		return inspection
	}
	result := detectComponents(document)
	inspection.Components = result.components
	inspection.Zones = result.zones
	inspection.Supported = len(result.components) > 0
	if !inspection.Supported {
		inspection.Reason = InspectionNoComponents
	}
	return inspection
}

type detectionResult struct {
	components []InspectComponent
	zones      []string
}

func detectComponents(document *xhtml.Node) detectionResult {
	_, refs := collectTargets(document)
	result := detectionResult{zones: collectZones(document)}

	// Marker mode: every element with data-pp-component becomes a component.
	for _, ref := range refs {
		name := strings.TrimSpace(nodeAttribute(ref.node, "data-pp-component"))
		if name == "" {
			continue
		}
		if len(result.components) >= maxInspectComponents {
			break
		}
		component := InspectComponent{
			ID:     strings.TrimSpace(nodeAttribute(ref.node, "data-pp-id")),
			Name:   firstNonEmpty(strings.TrimSpace(nodeAttribute(ref.node, "data-pp-name")), name),
			Target: ref.target,
		}
		if component.ID == "" {
			component.ID = ref.target
		}
		for _, field := range refs {
			if field == ref || field.index <= ref.index || !isDescendantNode(field.node, ref.node) {
				continue
			}
			if field.component != ref.target {
				continue
			}
			parsed := fieldOf(field)
			if parsed == nil {
				continue
			}
			if len(component.Fields) >= maxInspectFields {
				break
			}
			component.Fields = append(component.Fields, *parsed)
		}
		result.components = append(result.components, component)
	}
	if len(result.components) > 0 {
		return result
	}

	// Semantic fallback: treat the top-level sections of main/body as components.
	container := findElement(document, "main")
	if container == nil {
		container = findElement(document, "body")
	}
	if container == nil {
		return result
	}
	for child := container.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != xhtml.ElementNode {
			continue
		}
		switch child.Data {
		case "script", "style", "template", "noscript":
			continue
		}
		if len(result.components) >= maxInspectComponents {
			result.components = nil
			return result
		}
		ref := findRefByNode(refs, child)
		if ref == nil {
			continue
		}
		name := firstNonEmpty(semanticTitle(child), semanticTagName(child))
		component := InspectComponent{ID: ref.target, Name: name, Target: ref.target}
		collectSemanticFields(refs, child, &component)
		if len(component.Fields) == 0 && !hasSectionMarker(child) {
			continue
		}
		result.components = append(result.components, component)
	}
	return result
}

func collectSemanticFields(refs []*targetRef, section *xhtml.Node, component *InspectComponent) {
	for _, ref := range refs {
		if ref.node == section || !isDescendantNode(ref.node, section) {
			continue
		}
		if nodeAttribute(ref.node, "data-pp-component") != "" {
			continue
		}
		field := fieldOf(ref)
		if field == nil {
			continue
		}
		if len(component.Fields) >= maxInspectFields {
			return
		}
		component.Fields = append(component.Fields, *field)
	}
}

func collectZones(document *xhtml.Node) []string {
	seen := map[string]bool{}
	zones := make([]string, 0, 8)
	walk(document, func(node *xhtml.Node) {
		if node.Type != xhtml.ElementNode {
			return
		}
		zone := strings.TrimSpace(nodeAttribute(node, "data-pp-zone"))
		if zone == "" || seen[zone] {
			return
		}
		seen[zone] = true
		zones = append(zones, zone)
	})
	return zones
}

// fieldOf turns one target ref into an editable field, or nil when the element
// carries no editable value.
func fieldOf(ref *targetRef) *InspectField {
	node := ref.node
	if node == nil || node.Type != xhtml.ElementNode {
		return nil
	}
	fieldType := strings.ToLower(strings.TrimSpace(nodeAttribute(node, "data-pp-field-type")))
	key := strings.TrimSpace(nodeAttribute(node, "data-pp-field"))
	label := strings.TrimSpace(nodeAttribute(node, "data-pp-label"))
	if key == "" {
		// Semantic fallback: only well-known content elements are editable.
		switch node.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			key, label, fieldType = "heading", "标题", "text"
		case "p", "blockquote", "figcaption":
			key, label, fieldType = "text", "正文", "textarea"
		case "img":
			key, label, fieldType = "image", "图片", "image"
		case "a":
			key, label, fieldType = "link", "链接", "url"
		case "button":
			key, label, fieldType = "label", "按钮文字", "text"
		default:
			return nil
		}
	}
	if fieldType == "" {
		switch node.Data {
		case "img":
			fieldType = "image"
		case "a":
			fieldType = "url"
		case "textarea", "p", "blockquote":
			fieldType = "textarea"
		default:
			fieldType = "text"
		}
	}
	if label == "" {
		label = key
	}
	field := &InspectField{Key: key, Label: label, Type: fieldType, Target: ref.target}
	switch fieldType {
	case "url":
		field.Value = strings.TrimSpace(nodeAttribute(node, "href"))
		field.Attr = "href"
	case "image":
		field.Value = strings.TrimSpace(nodeAttribute(node, "src"))
		field.Attr = "src"
		if alt := strings.TrimSpace(nodeAttribute(node, "alt")); alt != "" {
			return field
		}
	case "boolean":
		_, hidden := attribute(node, "hidden")
		field.Value = formatBool(!hidden)
	default:
		field.Value = truncateRunes(textContent(node), maxInspectValue)
	}
	return field
}

func isDescendantNode(node, ancestor *xhtml.Node) bool {
	for current := node.Parent; current != nil; current = current.Parent {
		if current == ancestor {
			return true
		}
	}
	return false
}

func findRefByNode(refs []*targetRef, node *xhtml.Node) *targetRef {
	for _, ref := range refs {
		if ref.node == node {
			return ref
		}
	}
	return nil
}

func semanticTitle(node *xhtml.Node) string {
	var title string
	walk(node, func(child *xhtml.Node) {
		if title != "" || child.Type != xhtml.ElementNode {
			return
		}
		switch child.Data {
		case "h1", "h2", "h3", "h4":
			title = strings.TrimSpace(textContent(child))
		}
	})
	if len([]rune(title)) > 40 {
		title = string([]rune(title)[:40])
	}
	return title
}

func semanticTagName(node *xhtml.Node) string {
	switch node.Data {
	case "section":
		return "Section"
	case "article":
		return "Article"
	case "header":
		return "Header"
	case "footer":
		return "Footer"
	case "nav":
		return "Navigation"
	case "div":
		return "Block"
	default:
		return strings.ToUpper(node.Data[:1]) + node.Data[1:]
	}
}

func hasSectionMarker(node *xhtml.Node) bool {
	found := false
	walk(node, func(child *xhtml.Node) {
		if found || child.Type != xhtml.ElementNode {
			return
		}
		if nodeAttribute(child, "data-pp-component") != "" ||
			nodeAttribute(child, "data-pp-field") != "" ||
			child.Data == "section" || child.Data == "article" || child.Data == "header" ||
			child.Data == "footer" || child.Data == "nav" {
			found = true
		}
	})
	return found
}

func textContent(node *xhtml.Node) string {
	var builder strings.Builder
	var walkText func(*xhtml.Node)
	walkText = func(current *xhtml.Node) {
		if current.Type == xhtml.TextNode {
			builder.WriteString(current.Data)
			return
		}
		if current.Type == xhtml.ElementNode && (current.Data == "script" || current.Data == "style") {
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walkText(child)
		}
	}
	walkText(node)
	return strings.TrimSpace(builder.String())
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func formatBool(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// PageFileFor returns the package-relative HTML file of one page key. The key is
// the same vocabulary stored in customization.theme_edits.
func PageFileFor(theme InstalledTheme, pageKey string, design Design) (string, bool) {
	folders := theme.Manifest.Binding()
	pages := theme.Manifest.PageBindings()
	switch pageKey {
	case "home":
		if !theme.Capabilities.Home {
			return "", false
		}
		return pathpkg.Join(folders.HTML, pages.Home), true
	case "article":
		if !theme.Capabilities.Article {
			return "", false
		}
		return pathpkg.Join(folders.HTML, pages.Article), true
	case "article_edit":
		if !theme.Capabilities.ArticleEdit {
			return "", false
		}
		return pathpkg.Join(folders.HTML, pages.ArticleEdit), true
	}
	if strings.HasPrefix(pageKey, "page:") {
		page, ok := design.PageByID(strings.TrimPrefix(pageKey, "page:"))
		if !ok || page.ThemeTemplate == "" || !containsString(theme.Capabilities.PageTemplates, page.ThemeTemplate) {
			return "", false
		}
		return pathpkg.Join(folders.HTML, pages.Page, page.ThemeTemplate+".html"), true
	}
	if strings.HasPrefix(pageKey, "template:") {
		template := strings.TrimPrefix(pageKey, "template:")
		if !containsString(theme.Capabilities.PageTemplates, template) {
			return "", false
		}
		return pathpkg.Join(folders.HTML, pages.Page, template+".html"), true
	}
	if strings.HasPrefix(pageKey, "extra:") {
		id := strings.TrimPrefix(pageKey, "extra:")
		for _, extra := range theme.Capabilities.ExtraPages {
			if extra.ID == id && extra.File != "" {
				return pathpkg.Join(folders.HTML, extra.File), true
			}
		}
	}
	return "", false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
