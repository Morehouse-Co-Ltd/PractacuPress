// Package themes owns file based themes: the on-disk package format, the
// catalogue, the HTML renderer and the page-builder inspection service.
//
// A theme is a directory under the data root. Its only manifest is theme.json at
// the package root; every other piece is HTML, CSS, JS or WebAssembly under the
// folders the manifest binds. Packages are never stored in the database: the
// catalogue is rebuilt from disk at boot, and the site design document only keeps
// the active theme id plus per-site settings and page overrides.
package themes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ManifestFileName is the only root level JSON a package may contain.
const ManifestFileName = "theme.json"

// SchemaVersion is the manifest schema this build understands. A package with a
// higher schema is refused rather than guessed at.
const SchemaVersion = 3

// Package limits.
const (
	MaxManifestBytes   = 256 << 10
	MaxPageBytes       = 1 << 20
	MaxComponentBytes  = 256 << 10
	MaxAdminPageBytes  = 1 << 20
	MaxWasmBytes       = 16 << 20
	MaxPageTemplates   = 40
	MaxSettingsTabs    = 10
	MaxSettingFields   = 24
	MaxComponents      = 60
	MaxAdminPages      = 20
	MaxExtraPages      = 10
	MaxBackendRoutes   = 40
	MaxRoutesPerTheme  = 40
	MaxThemeNameRunes  = 40
	MaxThemeNoteRunes  = 300
	MaxAuthorRunes     = 80
	MaxHomepageRunes   = 300
	MaxSettingFieldKey = 40
)

// Default folder names. A manifest that omits folders uses exactly these, which
// is the "new default architecture" documented for theme authors.
const (
	DefaultHTMLFolder      = "assets/html"
	DefaultComponentFolder = "assets/component"
	DefaultAdminPageFolder = "assets/admin_page"
	DefaultGoFolder        = "assets/go"

	DefaultHomePage       = "index.html"
	DefaultArticlePage    = "article.html"
	DefaultArticleEdit    = "articleEdit.html"
	DefaultPageDirectory  = "page"
	DefaultBackendTimeout = 500 * time.Millisecond
	DefaultBackendMemory  = 128
)

// Sentinel errors. Handlers map them onto problem documents.
var (
	ErrInvalidPackage  = errors.New("themes: invalid package")
	ErrPackageTooLarge = errors.New("themes: package too large")
	ErrNotFound        = errors.New("themes: theme not found")
	ErrInUse           = errors.New("themes: theme is in use")
)

var (
	themeIDPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)
	fieldKeyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	primaryColorFormat = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	builtinThemeIDs    = map[string]struct{}{"default": {}, "night": {}, "custom": {}}
)

// Folders binds the optional content folders inside a package.
type Folders struct {
	HTML      string `json:"html,omitempty"`
	Component string `json:"component,omitempty"`
	AdminPage string `json:"admin_page,omitempty"`
	Go        string `json:"go,omitempty"`
}

// Pages binds page types to files inside the html folder.
type Pages struct {
	Home        string      `json:"home,omitempty"`
	Article     string      `json:"article,omitempty"`
	ArticleEdit string      `json:"article_edit,omitempty"`
	Page        string      `json:"page,omitempty"`
	Extra       []ExtraPage `json:"extra,omitempty"`
}

// ExtraPage is one additional page or directory the theme serves.
type ExtraPage struct {
	ID     string `json:"id"`
	Path   string `json:"path,omitempty"`
	Prefix string `json:"prefix,omitempty"`
	File   string `json:"file,omitempty"`
	Dir    string `json:"dir,omitempty"`
	Title  string `json:"title,omitempty"`
}

// SettingOption is one choice of a select field.
type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SettingField declares one editable theme setting. The shape mirrors the
// frontend ThemeSettingField so the settings page needs no second contract.
type SettingField struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Type        string          `json:"type"`
	Default     any             `json:"default,omitempty"`
	Hint        string          `json:"hint,omitempty"`
	Placeholder string          `json:"placeholder,omitempty"`
	Rows        int             `json:"rows,omitempty"`
	Min         *float64        `json:"min,omitempty"`
	Max         *float64        `json:"max,omitempty"`
	Step        *float64        `json:"step,omitempty"`
	MaxLength   int             `json:"maxLength,omitempty"`
	Options     []SettingOption `json:"options,omitempty"`
}

// SettingTab groups fields the same way the old admin/tabs.json did.
type SettingTab struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	Description string         `json:"description,omitempty"`
	Fields      []SettingField `json:"fields"`
}

// Component declares one addable component.
type Component struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Group       string         `json:"group,omitempty"`
	File        string         `json:"file"`
	Schema      []SettingField `json:"schema,omitempty"`
}

// AdminPage declares one page registered in the admin console.
type AdminPage struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	File  string `json:"file"`
	Icon  string `json:"icon,omitempty"`
	Order int    `json:"order,omitempty"`
}

// BackendRoute is one HTTP endpoint the theme's WebAssembly backend serves.
type BackendRoute struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Auth   string `json:"auth,omitempty"`
}

// Backend declares the optional Go/WebAssembly half of a theme.
type Backend struct {
	Entry       string         `json:"entry"`
	TimeoutMS   int            `json:"timeout_ms,omitempty"`
	MaxMemoryMB int            `json:"max_memory_mb,omitempty"`
	Routes      []BackendRoute `json:"routes"`
}

// Manifest is theme.json after defaults and validation.
type Manifest struct {
	Kind         string          `json:"kind"`
	Schema       int             `json:"schema"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	PrimaryColor string          `json:"primary_color,omitempty"`
	Version      string          `json:"version,omitempty"`
	Author       string          `json:"author,omitempty"`
	Homepage     string          `json:"homepage,omitempty"`
	License      string          `json:"license,omitempty"`
	Folders      Folders         `json:"folders,omitempty"`
	Pages        Pages           `json:"pages,omitempty"`
	Settings     []SettingTab    `json:"settings,omitempty"`
	Components   []Component     `json:"components,omitempty"`
	AdminPages   []AdminPage     `json:"admin_pages,omitempty"`
	Backend      *Backend        `json:"backend,omitempty"`
	Tokens       json.RawMessage `json:"tokens,omitempty"`
	Variant      string          `json:"variant,omitempty"`
	Preview      json.RawMessage `json:"preview,omitempty"`
	Assets       []string        `json:"assets,omitempty"`
}

// Binding returns the folder the manifest binds, with the documented defaults
// already applied. A manifest produced by ParseManifest always has these set;
// this helper covers a hand built value in tests.
func (m Manifest) Binding() Folders {
	folders := m.Folders
	if folders.HTML == "" {
		folders.HTML = DefaultHTMLFolder
	}
	if folders.Component == "" {
		folders.Component = DefaultComponentFolder
	}
	if folders.AdminPage == "" {
		folders.AdminPage = DefaultAdminPageFolder
	}
	if folders.Go == "" {
		folders.Go = DefaultGoFolder
	}
	return folders
}

// PageBindings returns the page file bindings with defaults already applied.
func (m Manifest) PageBindings() Pages {
	pages := m.Pages
	if pages.Home == "" {
		pages.Home = DefaultHomePage
	}
	if pages.Article == "" {
		pages.Article = DefaultArticlePage
	}
	if pages.ArticleEdit == "" {
		pages.ArticleEdit = DefaultArticleEdit
	}
	if pages.Page == "" {
		pages.Page = DefaultPageDirectory
	}
	return pages
}

// Capabilities is the file-level answer to "what can this package actually do".
// It is computed after extraction, so a manifest may declare a page whose file
// the author forgot; the page simply falls back to the default renderer.
type Capabilities struct {
	Home          bool        `json:"home"`
	Article       bool        `json:"article"`
	ArticleEdit   bool        `json:"article_edit"`
	PageTemplates []string    `json:"page_templates,omitempty"`
	ExtraPages    []ExtraPage `json:"extra_pages,omitempty"`
	Components    bool        `json:"components"`
	AdminPages    bool        `json:"admin_pages"`
	Backend       bool        `json:"backend"`
}

// CatalogTheme is the administrator and frontend projection of one installed
// package. Root never leaves the server.
type CatalogTheme struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	PrimaryColor string          `json:"primary_color"`
	Version      string          `json:"version"`
	Author       string          `json:"author,omitempty"`
	Homepage     string          `json:"homepage,omitempty"`
	License      string          `json:"license,omitempty"`
	Schema       int             `json:"schema"`
	InstalledAt  string          `json:"installed_at,omitempty"`
	Checksum     string          `json:"checksum,omitempty"`
	Source       string          `json:"source"`
	State        string          `json:"state"`
	LastError    string          `json:"last_error,omitempty"`
	Tokens       json.RawMessage `json:"tokens,omitempty"`
	Variant      string          `json:"variant,omitempty"`
	Preview      json.RawMessage `json:"preview,omitempty"`
	Settings     []SettingTab    `json:"settings,omitempty"`
	Components   []Component     `json:"components,omitempty"`
	AdminPages   []AdminPage     `json:"admin_pages,omitempty"`
	Backend      *Backend        `json:"backend,omitempty"`
	Capabilities Capabilities    `json:"capabilities"`
	// AdminPageBase is the public asset prefix the admin page files live under,
	// for example /themes/aurora/assets/admin_page. Empty when the package has no
	// admin pages.
	AdminPageBase string `json:"admin_page_base,omitempty"`
}

// ParseManifest decodes and validates one theme.json.
func ParseManifest(data []byte) (Manifest, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return Manifest{}, fmt.Errorf("%w: %s is empty", ErrInvalidPackage, ManifestFileName)
	}
	if len(data) > MaxManifestBytes {
		return Manifest{}, fmt.Errorf("%w: %s exceeds %d bytes", ErrPackageTooLarge, ManifestFileName, MaxManifestBytes)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: %s is not valid JSON: %v", ErrInvalidPackage, ManifestFileName, err)
	}
	if err := normalizeManifest(&manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// normalizeManifest applies defaults and validates every field.
func normalizeManifest(manifest *Manifest) error {
	if !strings.EqualFold(strings.TrimSpace(manifest.Kind), "pp-theme") {
		return fmt.Errorf("%w: theme.json kind must be \"pp-theme\"", ErrInvalidPackage)
	}
	manifest.Kind = "pp-theme"
	if manifest.Schema == 0 {
		return fmt.Errorf("%w: theme.json schema is required (current %d)", ErrInvalidPackage, SchemaVersion)
	}
	if manifest.Schema > SchemaVersion {
		return fmt.Errorf("%w: theme.json schema %d is newer than this build (%d); upgrade the program",
			ErrInvalidPackage, manifest.Schema, SchemaVersion)
	}
	if manifest.Schema != SchemaVersion {
		return fmt.Errorf("%w: theme.json schema must be %d (legacy v1/v2 packages are not accepted; see docs/themes/10-migration.md)",
			ErrInvalidPackage, SchemaVersion)
	}
	manifest.ID = strings.TrimSpace(manifest.ID)
	if !themeIDPattern.MatchString(manifest.ID) {
		return fmt.Errorf("%w: theme id must match ^[a-z0-9][a-z0-9_-]{1,63}$", ErrInvalidPackage)
	}
	if _, builtin := builtinThemeIDs[manifest.ID]; builtin {
		return fmt.Errorf("%w: theme id %q is reserved by a built-in theme", ErrInvalidPackage, manifest.ID)
	}
	manifest.Name = trimRunes(strings.TrimSpace(manifest.Name), MaxThemeNameRunes)
	if manifest.Name == "" {
		return fmt.Errorf("%w: theme name is required", ErrInvalidPackage)
	}
	manifest.Description = strings.TrimSpace(trimRunes(manifest.Description, MaxThemeNoteRunes))
	manifest.PrimaryColor = strings.TrimSpace(manifest.PrimaryColor)
	if manifest.PrimaryColor != "" && !primaryColorFormat.MatchString(manifest.PrimaryColor) {
		return fmt.Errorf("%w: primary_color must be #RRGGBB", ErrInvalidPackage)
	}
	manifest.Version = trimRunes(strings.TrimSpace(manifest.Version), 40)
	manifest.Author = trimRunes(strings.TrimSpace(manifest.Author), MaxAuthorRunes)
	manifest.Homepage = trimRunes(strings.TrimSpace(manifest.Homepage), MaxHomepageRunes)
	if manifest.Homepage != "" && !validHomepage(manifest.Homepage) {
		return fmt.Errorf("%w: homepage must be an http(s) URL", ErrInvalidPackage)
	}
	manifest.License = trimRunes(strings.TrimSpace(manifest.License), 40)

	switch manifest.Variant {
	case "", "classic", "bento", "daylight":
	default:
		return fmt.Errorf("%w: variant must be classic, bento or daylight", ErrInvalidPackage)
	}

	folders := manifest.Binding()
	for _, field := range []struct {
		name  string
		value string
	}{
		{name: "folders.html", value: folders.HTML},
		{name: "folders.component", value: folders.Component},
		{name: "folders.admin_page", value: folders.AdminPage},
		{name: "folders.go", value: folders.Go},
	} {
		if err := validateFolderPath(field.name, field.value); err != nil {
			return err
		}
	}
	manifest.Folders = folders

	pages := manifest.PageBindings()
	if err := validateFileIn("pages.home", pages.Home, ".html"); err != nil {
		return err
	}
	if err := validateFileIn("pages.article", pages.Article, ".html"); err != nil {
		return err
	}
	if err := validateFileIn("pages.article_edit", pages.ArticleEdit, ".html"); err != nil {
		return err
	}
	if err := validateFolderPath("pages.page", pages.Page); err != nil {
		return err
	}
	manifest.Pages = pages
	if err := normalizeExtraPages(&manifest.Pages); err != nil {
		return err
	}

	if err := normalizeSettings(&manifest.Settings); err != nil {
		return err
	}
	if err := normalizeComponents(&manifest.Components); err != nil {
		return err
	}
	if err := normalizeAdminPages(&manifest.AdminPages); err != nil {
		return err
	}
	if err := normalizeBackend(&manifest.Backend); err != nil {
		return err
	}
	if len(manifest.Tokens) > 0 && !isJSONObject(manifest.Tokens) {
		return fmt.Errorf("%w: tokens must be a JSON object", ErrInvalidPackage)
	}
	if len(manifest.Preview) > 0 && !isJSONObject(manifest.Preview) {
		return fmt.Errorf("%w: preview must be a JSON object", ErrInvalidPackage)
	}
	if len(manifest.Assets) > 200 {
		return fmt.Errorf("%w: assets may list at most 200 files", ErrInvalidPackage)
	}
	return nil
}

func normalizeExtraPages(pages *Pages) error {
	if len(pages.Extra) > MaxExtraPages {
		return fmt.Errorf("%w: pages.extra may contain at most %d entries", ErrInvalidPackage, MaxExtraPages)
	}
	seen := make(map[string]struct{}, len(pages.Extra))
	for index := range pages.Extra {
		page := &pages.Extra[index]
		page.ID = strings.TrimSpace(page.ID)
		if !themeIDPattern.MatchString(page.ID) {
			return fmt.Errorf("%w: pages.extra[%d].id is not a valid id", ErrInvalidPackage, index)
		}
		if _, duplicate := seen[page.ID]; duplicate {
			return fmt.Errorf("%w: pages.extra id %q is duplicated", ErrInvalidPackage, page.ID)
		}
		seen[page.ID] = struct{}{}
		page.Title = trimRunes(strings.TrimSpace(page.Title), 80)
		hasFile := strings.TrimSpace(page.File) != ""
		hasDir := strings.TrimSpace(page.Dir) != ""
		if hasFile == hasDir {
			return fmt.Errorf("%w: pages.extra[%d] must declare exactly one of file or dir", ErrInvalidPackage, index)
		}
		if hasFile {
			if page.Path == "" || page.Prefix != "" {
				return fmt.Errorf("%w: pages.extra[%d] with file requires path and no prefix", ErrInvalidPackage, index)
			}
			if err := validateFileIn("pages.extra.file", page.File, ".html"); err != nil {
				return err
			}
			page.File = cleanRelative(page.File)
		} else {
			if page.Path != "" || page.Prefix == "" {
				return fmt.Errorf("%w: pages.extra[%d] with dir requires prefix and no path", ErrInvalidPackage, index)
			}
			if err := validateFolderPath("pages.extra.dir", page.Dir); err != nil {
				return err
			}
			page.Dir = cleanRelative(page.Dir)
		}
		target := page.Path
		if target == "" {
			target = page.Prefix
		}
		if err := validateRoutePrefix(target); err != nil {
			return fmt.Errorf("%w: pages.extra[%d]: %v", ErrInvalidPackage, index, err)
		}
	}
	return nil
}

// validateRoutePrefix rejects a public route the host owns or a value that is
// not a clean absolute path.
func validateRoutePrefix(value string) error {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/") {
		return errors.New("route must start with /")
	}
	if len(value) > 200 || strings.ContainsAny(value, "?#\\\x00") || strings.Contains(value, "//") {
		return errors.New("route contains an invalid character")
	}
	value = strings.TrimSuffix(value, "/")
	if value == "" {
		return errors.New("route must not be the site root")
	}
	segments := strings.Split(strings.TrimPrefix(value, "/"), "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return errors.New("route contains an invalid segment")
		}
		if segment != strings.ToLower(segment) {
			return errors.New("route segments must be lowercase")
		}
	}
	if reservedRouteSegments[segments[0]] {
		return fmt.Errorf("route /%s is reserved by the host", segments[0])
	}
	if value == "/sitemap.xml" || value == "/robots.txt" || value == "/rss.xml" ||
		value == "/atom.xml" || value == "/feed.xml" {
		return errors.New("route is reserved by the host")
	}
	return nil
}

// reservedRouteSegments are first path segments the server owns. A theme page
// mounted there would shadow the API, the admin console, auth flows, the editor
// or the theme asset server.
var reservedRouteSegments = map[string]bool{
	"api": true, "admin": true, "write": true, "themes": true, "plugins": true,
	"assets": true, "healthz": true, "readyz": true, "metrics": true,
	"setup": true, "login": true, "register": true, "forgot-password": true,
	"reset-password": true, "verify-email": true, "newsletter": true,
	"me": true, "messages": true, "notifications": true, "a": true, "p": true,
	"u": true, "category": true, "tag": true,
}

func normalizeSettings(tabs *[]SettingTab) error {
	if len(*tabs) > MaxSettingsTabs {
		return fmt.Errorf("%w: settings may declare at most %d tabs", ErrInvalidPackage, MaxSettingsTabs)
	}
	seen := make(map[string]struct{}, len(*tabs))
	for index := range *tabs {
		tab := &(*tabs)[index]
		tab.ID = strings.TrimSpace(tab.ID)
		if !themeIDPattern.MatchString(tab.ID) {
			return fmt.Errorf("%w: settings[%d].id is not a valid id", ErrInvalidPackage, index)
		}
		if _, duplicate := seen[tab.ID]; duplicate {
			return fmt.Errorf("%w: settings id %q is duplicated", ErrInvalidPackage, tab.ID)
		}
		seen[tab.ID] = struct{}{}
		tab.Label = trimRunes(strings.TrimSpace(tab.Label), 80)
		if tab.Label == "" {
			return fmt.Errorf("%w: settings[%d].label is required", ErrInvalidPackage, index)
		}
		tab.Description = trimRunes(strings.TrimSpace(tab.Description), 240)
		if len(tab.Fields) == 0 || len(tab.Fields) > MaxSettingFields {
			return fmt.Errorf("%w: settings[%d] must declare 1-%d fields", ErrInvalidPackage, index, MaxSettingFields)
		}
		seenFields := make(map[string]struct{}, len(tab.Fields))
		for fieldIndex := range tab.Fields {
			field := &tab.Fields[fieldIndex]
			if err := normalizeSettingField(field); err != nil {
				return fmt.Errorf("%w: settings[%d].fields[%d]: %v", ErrInvalidPackage, index, fieldIndex, err)
			}
			if _, duplicate := seenFields[field.Key]; duplicate {
				return fmt.Errorf("%w: settings[%d] field %q is duplicated", ErrInvalidPackage, index, field.Key)
			}
			seenFields[field.Key] = struct{}{}
		}
	}
	return nil
}

func normalizeSettingField(field *SettingField) error {
	field.Key = strings.TrimSpace(field.Key)
	if !fieldKeyPattern.MatchString(field.Key) {
		return errors.New("key must match ^[a-z][a-z0-9_]*$")
	}
	field.Label = trimRunes(strings.TrimSpace(field.Label), 80)
	if field.Label == "" {
		return errors.New("label is required")
	}
	field.Type = strings.ToLower(strings.TrimSpace(field.Type))
	switch field.Type {
	case "text", "textarea", "number", "toggle", "select", "color":
	default:
		return errors.New("type must be text, textarea, number, toggle, select or color")
	}
	field.Hint = trimRunes(strings.TrimSpace(field.Hint), 240)
	field.Placeholder = trimRunes(strings.TrimSpace(field.Placeholder), 120)
	if field.MaxLength < 0 || field.MaxLength > 4000 {
		return errors.New("maxLength must be between 0 and 4000")
	}
	if field.Rows < 0 || field.Rows > 8 {
		return errors.New("rows must be between 0 and 8")
	}
	if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
		return errors.New("min must not exceed max")
	}
	if field.Type == "select" {
		if len(field.Options) == 0 || len(field.Options) > 24 {
			return errors.New("select fields must declare 1-24 options")
		}
		for index := range field.Options {
			field.Options[index].Value = trimRunes(strings.TrimSpace(field.Options[index].Value), 80)
			field.Options[index].Label = trimRunes(strings.TrimSpace(field.Options[index].Label), 80)
			if field.Options[index].Value == "" || field.Options[index].Label == "" {
				return errors.New("select options need a value and a label")
			}
		}
	} else if len(field.Options) > 0 {
		return errors.New("options are only valid on select fields")
	}
	if field.Default != nil {
		switch field.Type {
		case "number":
			if _, ok := numberValue(field.Default); !ok {
				return errors.New("default must be a number")
			}
		case "toggle":
			if _, ok := field.Default.(bool); !ok {
				return errors.New("default must be a boolean")
			}
		default:
			text, ok := field.Default.(string)
			if !ok {
				return errors.New("default must be a string")
			}
			if len([]rune(text)) > 4000 {
				return errors.New("default is too long")
			}
		}
	}
	return nil
}

func normalizeComponents(components *[]Component) error {
	if len(*components) > MaxComponents {
		return fmt.Errorf("%w: components may declare at most %d entries", ErrInvalidPackage, MaxComponents)
	}
	seen := make(map[string]struct{}, len(*components))
	for index := range *components {
		component := &(*components)[index]
		component.ID = strings.TrimSpace(component.ID)
		if !themeIDPattern.MatchString(component.ID) {
			return fmt.Errorf("%w: components[%d].id is not a valid id", ErrInvalidPackage, index)
		}
		if _, duplicate := seen[component.ID]; duplicate {
			return fmt.Errorf("%w: component id %q is duplicated", ErrInvalidPackage, component.ID)
		}
		seen[component.ID] = struct{}{}
		component.Name = trimRunes(strings.TrimSpace(component.Name), 80)
		if component.Name == "" {
			return fmt.Errorf("%w: components[%d].name is required", ErrInvalidPackage, index)
		}
		component.Description = trimRunes(strings.TrimSpace(component.Description), 240)
		component.Group = trimRunes(strings.TrimSpace(component.Group), 40)
		if err := validateFileIn("components.file", component.File, ".html"); err != nil {
			return err
		}
		component.File = cleanRelative(component.File)
		if len(component.Schema) > MaxSettingFields {
			return fmt.Errorf("%w: components[%d] may declare at most %d fields", ErrInvalidPackage, index, MaxSettingFields)
		}
		for fieldIndex := range component.Schema {
			if err := normalizeSettingField(&component.Schema[fieldIndex]); err != nil {
				return fmt.Errorf("%w: components[%d].schema[%d]: %v", ErrInvalidPackage, index, fieldIndex, err)
			}
		}
	}
	return nil
}

func normalizeAdminPages(pages *[]AdminPage) error {
	if len(*pages) > MaxAdminPages {
		return fmt.Errorf("%w: admin_pages may declare at most %d entries", ErrInvalidPackage, MaxAdminPages)
	}
	seen := make(map[string]struct{}, len(*pages))
	for index := range *pages {
		page := &(*pages)[index]
		page.ID = strings.TrimSpace(page.ID)
		if !themeIDPattern.MatchString(page.ID) {
			return fmt.Errorf("%w: admin_pages[%d].id is not a valid id", ErrInvalidPackage, index)
		}
		if _, duplicate := seen[page.ID]; duplicate {
			return fmt.Errorf("%w: admin page id %q is duplicated", ErrInvalidPackage, page.ID)
		}
		seen[page.ID] = struct{}{}
		page.Label = trimRunes(strings.TrimSpace(page.Label), 40)
		if page.Label == "" {
			return fmt.Errorf("%w: admin_pages[%d].label is required", ErrInvalidPackage, index)
		}
		if err := validateFileIn("admin_pages.file", page.File, ".html"); err != nil {
			return err
		}
		page.File = cleanRelative(page.File)
		page.Icon = trimRunes(strings.TrimSpace(page.Icon), 40)
	}
	return nil
}

func normalizeBackend(backend **Backend) error {
	if *backend == nil {
		return nil
	}
	value := *backend
	value.Entry = strings.TrimSpace(value.Entry)
	if value.Entry == "" {
		return fmt.Errorf("%w: backend.entry is required", ErrInvalidPackage)
	}
	if err := validateFileIn("backend.entry", value.Entry, ".wasm"); err != nil {
		return err
	}
	value.Entry = cleanRelative(value.Entry)
	if value.TimeoutMS < 0 {
		return fmt.Errorf("%w: backend.timeout_ms must not be negative", ErrInvalidPackage)
	}
	if value.TimeoutMS == 0 {
		value.TimeoutMS = int(DefaultBackendTimeout / time.Millisecond)
	}
	if value.TimeoutMS > 30_000 {
		return fmt.Errorf("%w: backend.timeout_ms must be at most 30000", ErrInvalidPackage)
	}
	if value.MaxMemoryMB == 0 {
		value.MaxMemoryMB = DefaultBackendMemory
	}
	if value.MaxMemoryMB < 16 || value.MaxMemoryMB > 512 {
		return fmt.Errorf("%w: backend.max_memory_mb must be between 16 and 512", ErrInvalidPackage)
	}
	if len(value.Routes) == 0 || len(value.Routes) > MaxBackendRoutes {
		return fmt.Errorf("%w: backend.routes must declare 1-%d routes", ErrInvalidPackage, MaxBackendRoutes)
	}
	seen := make(map[string]struct{}, len(value.Routes))
	for index := range value.Routes {
		route := &value.Routes[index]
		route.Method = strings.ToUpper(strings.TrimSpace(route.Method))
		switch route.Method {
		case "GET", "POST", "PUT", "PATCH", "DELETE":
		default:
			return fmt.Errorf("%w: backend.routes[%d].method is not supported", ErrInvalidPackage, index)
		}
		route.Path = strings.TrimSpace(route.Path)
		if !strings.HasPrefix(route.Path, "/") || len(route.Path) > 200 ||
			strings.ContainsAny(route.Path, "?#\\\x00") || strings.Contains(route.Path, "//") {
			return fmt.Errorf("%w: backend.routes[%d].path must be a clean absolute path", ErrInvalidPackage, index)
		}
		if route.Path != "/" {
			route.Path = strings.TrimSuffix(route.Path, "/")
		}
		if strings.Contains(route.Path, "..") {
			return fmt.Errorf("%w: backend.routes[%d].path must not contain ..", ErrInvalidPackage, index)
		}
		switch route.Auth {
		case "", "public", "member", "admin":
		default:
			return fmt.Errorf("%w: backend.routes[%d].auth must be public, member or admin", ErrInvalidPackage, index)
		}
		if route.Auth == "" {
			route.Auth = "public"
		}
		key := route.Method + " " + route.Path
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("%w: backend route %s is duplicated", ErrInvalidPackage, key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// validateFolderPath normalises a binding folder and rejects unsafe values.
func validateFolderPath(field, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("%w: %s must not be empty", ErrInvalidPackage, field)
	}
	if err := validateRelativePath(field, value); err != nil {
		return err
	}
	return nil
}

// validateFileIn checks a file binding.
func validateFileIn(field, value, extension string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("%w: %s must not be empty", ErrInvalidPackage, field)
	}
	if err := validateRelativePath(field, value); err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(value), extension) {
		return fmt.Errorf("%w: %s must end with %s", ErrInvalidPackage, field, extension)
	}
	return nil
}

// validateRelativePath rejects absolute paths, traversal and Windows traps.
func validateRelativePath(field, value string) error {
	if strings.ContainsRune(value, 0) || strings.ContainsRune(value, ':') {
		return fmt.Errorf("%w: %s contains a forbidden character", ErrInvalidPackage, field)
	}
	if strings.Contains(value, `\`) {
		return fmt.Errorf("%w: %s must use / separators", ErrInvalidPackage, field)
	}
	if strings.HasPrefix(value, "/") {
		return fmt.Errorf("%w: %s must be relative", ErrInvalidPackage, field)
	}
	clean := cleanRelative(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%w: %s escapes the package", ErrInvalidPackage, field)
	}
	for _, segment := range strings.Split(clean, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("%w: %s contains an invalid segment", ErrInvalidPackage, field)
		}
		if strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") {
			return fmt.Errorf("%w: %s ends a segment with a dot or space", ErrInvalidPackage, field)
		}
	}
	return nil
}

func cleanRelative(value string) string {
	segments := make([]string, 0, 8)
	for _, segment := range strings.Split(value, "/") {
		switch segment {
		case "", ".":
			continue
		case "..":
			return "../" + strings.Join(segments, "/")
		default:
			segments = append(segments, segment)
		}
	}
	return strings.Join(segments, "/")
}

func validHomepage(value string) bool {
	lower := strings.ToLower(value)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}

func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

// trimRunes truncates to max runes without splitting a UTF-8 encoding.
func trimRunes(value string, max int) string {
	if max <= 0 || utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max])
}
