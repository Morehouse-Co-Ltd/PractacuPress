package themes

import (
	"errors"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/practacu/practacu-press/internal/plugins"
)

// Backend runs the WebAssembly half of installed themes.
//
// It owns a dedicated plugin host so theme backends never appear in the extension
// catalogue and never share a runtime with an extension package. A theme backend
// is declared in theme.json; the host manifest is synthesized from that
// declaration, which is why the plugin is installed as a "virtual" plugin.
type BackendHost struct {
	host *plugins.Host

	mu  sync.RWMutex
	ids map[string]string // theme id -> host plugin id
}

// NewBackend opens the dedicated theme backend host.
func NewBackend(logger *slog.Logger) (*BackendHost, error) {
	host, err := plugins.New(plugins.Options{Logger: logger})
	if err != nil {
		return nil, err
	}
	return &BackendHost{host: host, ids: make(map[string]string)}, nil
}

// Close releases every compiled theme backend.
func (b *BackendHost) Close() error {
	if b == nil || b.host == nil {
		return nil
	}
	return b.host.Close()
}

// Install compiles and enables the backend of one theme. A theme without a
// backend declaration uninstalls a previous one. An error means the package must
// not be installed: the caller rolls the import back.
func (b *BackendHost) Install(theme InstalledTheme) error {
	if b == nil || b.host == nil {
		return nil
	}
	themeID := theme.Manifest.ID
	if theme.Manifest.Backend == nil {
		b.Uninstall(themeID)
		return nil
	}
	hostID := virtualPluginID(themeID)
	if _, installed := b.host.Get(hostID); installed {
		if err := b.host.Remove(hostID); err != nil {
			return err
		}
	}
	manifest, err := backendManifest(theme, hostID)
	if err != nil {
		return err
	}
	if _, err := b.host.InstallVirtual(manifest, theme.Root); err != nil {
		return err
	}
	if _, err := b.host.Enable(hostID); err != nil {
		_ = b.host.Remove(hostID)
		return err
	}
	b.mu.Lock()
	b.ids[themeID] = hostID
	b.mu.Unlock()
	return nil
}

// Uninstall unloads the backend of one theme, if any. It is safe to call for a
// theme that never had one.
func (b *BackendHost) Uninstall(themeID string) {
	if b == nil || b.host == nil {
		return
	}
	hostID := virtualPluginID(themeID)
	if _, installed := b.host.Get(hostID); installed {
		_ = b.host.Remove(hostID)
	}
	b.mu.Lock()
	delete(b.ids, themeID)
	b.mu.Unlock()
}

// Serve forwards one theme backend route to the sandboxed module. The request
// path is rewritten into the shape the plugin host parses: /<plugin id><route>.
func (b *BackendHost) Serve(w http.ResponseWriter, r *http.Request, themeID, routePath string) bool {
	if b == nil || b.host == nil {
		return false
	}
	b.mu.RLock()
	hostID := b.ids[themeID]
	b.mu.RUnlock()
	if hostID == "" {
		return false
	}
	cloned := r.Clone(r.Context())
	cloned.URL.Path = "/" + hostID + "/" + strings.TrimPrefix(routePath, "/")
	cloned.RequestURI = cloned.URL.RequestURI()
	b.host.APIHandler("/").ServeHTTP(w, cloned)
	return true
}

// backendManifest synthesizes the plugin manifest of one theme backend. Route
// permissions are derived from the declared auth level; a theme author does not
// repeat them in theme.json.
func backendManifest(theme InstalledTheme, hostID string) (plugins.Manifest, error) {
	backend := theme.Manifest.Backend
	if backend == nil {
		return plugins.Manifest{}, errors.New("themes: backend is not declared")
	}
	folders := theme.Manifest.Binding()
	routes := make([]plugins.Route, 0, len(backend.Routes))
	permissions := make(map[string]bool, 3)
	for _, route := range backend.Routes {
		auth := route.Auth
		if auth == "" {
			auth = "public"
		}
		routes = append(routes, plugins.Route{Method: route.Method, Path: route.Path, Auth: auth})
		switch auth {
		case "public":
			permissions[string(plugins.PermHTTPPublic)] = true
		case "member":
			permissions[string(plugins.PermHTTPMember)] = true
		case "admin":
			permissions[string(plugins.PermAdminRoute)] = true
		}
	}
	names := make([]string, 0, len(permissions))
	for permission := range permissions {
		names = append(names, permission)
	}
	sort.Strings(names)
	version := strings.TrimSpace(theme.Manifest.Version)
	if version == "" {
		version = "0.0.0"
	}
	return plugins.Manifest{
		ManifestVersion: 1,
		ID:              hostID,
		Name:            theme.Manifest.Name,
		Version:         version,
		Description:     theme.Manifest.Description,
		Runtime:         "wasm",
		Backend: &plugins.Backend{
			Entry:       path.Join(folders.Go, backend.Entry),
			ABI:         "wasi-json-v1",
			TimeoutMS:   backend.TimeoutMS,
			MaxMemoryMB: backend.MaxMemoryMB,
			Routes:      routes,
		},
		Permissions: names,
	}, nil
}

// virtualPluginID maps a theme id to a plugin id. The theme id already matches
// the plugin id character class (lowercase letters, digits, dash and underscore),
// so the namespace prefix is the only change; keeping underscores avoids two
// distinct themes mapping to the same host id.
func virtualPluginID(themeID string) string {
	return "theme." + strings.ToLower(strings.TrimSpace(themeID))
}
