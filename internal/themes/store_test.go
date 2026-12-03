package themes

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func minimalManifest(overrides map[string]any) []byte {
	value := map[string]any{
		"kind":          "pp-theme",
		"schema":        SchemaVersion,
		"id":            "aurora",
		"name":          "Aurora",
		"description":   "极光专题",
		"primary_color": "#7aa2ff",
	}
	for key, item := range overrides {
		if item == nil {
			delete(value, key)
			continue
		}
		value[key] = item
	}
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}

func TestParseManifestAppliesDefaults(t *testing.T) {
	manifest, err := ParseManifest(minimalManifest(nil))
	require.NoError(t, err)

	require.Equal(t, DefaultHTMLFolder, manifest.Folders.HTML)
	require.Equal(t, DefaultComponentFolder, manifest.Folders.Component)
	require.Equal(t, DefaultAdminPageFolder, manifest.Folders.AdminPage)
	require.Equal(t, DefaultGoFolder, manifest.Folders.Go)
	require.Equal(t, DefaultHomePage, manifest.Pages.Home)
	require.Equal(t, DefaultArticlePage, manifest.Pages.Article)
	require.Equal(t, DefaultArticleEdit, manifest.Pages.ArticleEdit)
	require.Equal(t, DefaultPageDirectory, manifest.Pages.Page)
	require.Equal(t, "#7aa2ff", manifest.PrimaryColor)
}

func TestParseManifestRejectsInvalidPackages(t *testing.T) {
	cases := map[string][]byte{
		"not json":      []byte("{"),
		"wrong kind":    minimalManifest(map[string]any{"kind": "plugin"}),
		"missing name":  minimalManifest(map[string]any{"name": nil}),
		"schema two":    minimalManifest(map[string]any{"schema": 2}),
		"schema future": minimalManifest(map[string]any{"schema": 4}),
		"reserved id":   minimalManifest(map[string]any{"id": "default"}),
		"bad id":        minimalManifest(map[string]any{"id": "Aurora!"}),
		"bad color":     minimalManifest(map[string]any{"primary_color": "blue"}),
		"traversal":     minimalManifest(map[string]any{"folders": map[string]any{"html": "../outside"}}),
		"windows path":  minimalManifest(map[string]any{"folders": map[string]any{"html": `assets\html`}}),
		"bad variant":   minimalManifest(map[string]any{"variant": "neon"}),
	}
	for name, raw := range cases {
		_, err := ParseManifest(raw)
		require.ErrorIs(t, err, ErrInvalidPackage, name)
	}

	// Duplicate ids across tabs are rejected even though each tab alone is valid.
	duplicate := minimalManifest(map[string]any{"settings": []any{
		settingTabJSON("home"),
		settingTabJSON("home"),
	}})
	_, err := ParseManifest(duplicate)
	require.ErrorIs(t, err, ErrInvalidPackage)
}

func settingTabJSON(id string) map[string]any {
	return map[string]any{
		"id":    id,
		"label": "首页",
		"fields": []any{
			map[string]any{"key": "eyebrow", "label": "眉题", "type": "text", "default": "A"},
		},
	}
}

func TestParseManifestValidatesSettingsAndComponents(t *testing.T) {
	tabs := []any{settingTabJSON("home")}
	manifest, err := ParseManifest(minimalManifest(map[string]any{
		"settings":   tabs,
		"components": []any{map[string]any{"id": "pricing", "name": "价格表", "file": "pricing.html"}},
		"admin_pages": []any{
			map[string]any{"id": "aurora-home", "label": "Aurora 首页", "file": "home.html"},
		},
	}))
	require.NoError(t, err)
	require.Len(t, manifest.Settings, 1)
	require.Equal(t, "pricing.html", manifest.Components[0].File)

	badField := minimalManifest(map[string]any{"settings": []any{map[string]any{
		"id":     "home",
		"label":  "首页",
		"fields": []any{map[string]any{"key": "bad-key", "label": "x", "type": "text"}},
	}}})
	_, err = ParseManifest(badField)
	require.ErrorIs(t, err, ErrInvalidPackage)

	badType := minimalManifest(map[string]any{"settings": []any{map[string]any{
		"id":     "home",
		"label":  "首页",
		"fields": []any{map[string]any{"key": "x", "label": "x", "type": "video"}},
	}}})
	_, err = ParseManifest(badType)
	require.ErrorIs(t, err, ErrInvalidPackage)
}

func TestParseManifestValidatesExtraPagesAndBackend(t *testing.T) {
	valid := minimalManifest(map[string]any{
		"pages": map[string]any{
			"extra": []any{map[string]any{"id": "archive", "path": "/articles", "file": "archive.html"}},
		},
		"backend": map[string]any{
			"entry":      "theme.wasm",
			"timeout_ms": 500,
			"routes": []any{
				map[string]any{"method": "GET", "path": "/stats", "auth": "public"},
			},
		},
	})
	manifest, err := ParseManifest(valid)
	require.NoError(t, err)
	require.Len(t, manifest.Pages.Extra, 1)
	require.Equal(t, "/articles", manifest.Pages.Extra[0].Path)
	require.Equal(t, "public", manifest.Backend.Routes[0].Auth)

	for name, manifestValue := range map[string]map[string]any{
		"reserved route": {"pages": map[string]any{"extra": []any{
			map[string]any{"id": "api", "path": "/api/v1/x", "file": "x.html"},
		}}},
		"file and dir": {"pages": map[string]any{"extra": []any{
			map[string]any{"id": "both", "path": "/both", "file": "both.html", "dir": "both"},
		}}},
		"bad method": {"backend": map[string]any{
			"entry":  "theme.wasm",
			"routes": []any{map[string]any{"method": "TRACE", "path": "/x"}},
		}},
		"bad entry": {"backend": map[string]any{
			"entry":  "theme.exe",
			"routes": []any{map[string]any{"method": "GET", "path": "/x"}},
		}},
		"bad auth": {"backend": map[string]any{
			"entry":  "theme.wasm",
			"routes": []any{map[string]any{"method": "GET", "path": "/x", "auth": "root"}},
		}},
	} {
		_, err := ParseManifest(minimalManifest(manifestValue))
		require.ErrorIs(t, err, ErrInvalidPackage, name)
	}
}

func zipFile(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	buffer := &bytes.Buffer{}
	writer := zip.NewWriter(buffer)
	for name, data := range entries {
		file, err := writer.Create(name)
		require.NoError(t, err)
		_, err = file.Write([]byte(data))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buffer.Bytes()
}

func themeEntries(manifest map[string]any, extra map[string]string) map[string]string {
	entries := map[string]string{
		ManifestFileName:           string(minimalManifest(manifest)),
		"assets/html/index.html":   "<!doctype html><html><body><main data-pp-zone=\"content\"></main></body></html>",
		"assets/html/article.html": "<!doctype html><html><body><article data-pp-zone=\"content\"></article></body></html>",
	}
	for name, data := range extra {
		entries[name] = data
	}
	return entries
}

type recordingHooks struct {
	installed []string
	removed   []string
	failNext  bool
}

func (h *recordingHooks) install(theme InstalledTheme) error {
	if h.failNext {
		return os.ErrPermission
	}
	h.installed = append(h.installed, theme.Manifest.ID)
	return nil
}

func (h *recordingHooks) remove(id string) {
	h.removed = append(h.removed, id)
}

func TestStoreImportScanUpgradeAndRemove(t *testing.T) {
	dataDir := t.TempDir()
	hooks := &recordingHooks{}
	store, err := Open(Options{
		DataDir:   dataDir,
		OnInstall: hooks.install,
		OnRemove:  hooks.remove,
	})
	require.NoError(t, err)

	entries := themeEntries(map[string]any{
		"components": []any{map[string]any{"id": "pricing", "name": "价格表", "file": "pricing.html"}},
	}, map[string]string{
		"assets/html/page/about.html":   "<html><body>about</body></html>",
		"assets/component/pricing.html": "<section data-pp-component=\"pricing\"></section>",
		"assets/admin_page/home.html":   "<html><body>admin</body></html>",
	})
	sha, err := store.Import(bytes.NewReader(zipFile(t, entries)), 0)
	require.NoError(t, err)
	require.Equal(t, "aurora", sha.ID)
	require.True(t, sha.Capabilities.Home)
	require.True(t, sha.Capabilities.Article)
	require.True(t, sha.Capabilities.Components)
	require.Equal(t, []string{"about"}, sha.Capabilities.PageTemplates)
	require.Len(t, hooks.installed, 1)

	root := filepath.Join(dataDir, "themes", "aurora")
	require.FileExists(t, filepath.Join(root, ManifestFileName))
	archives, err := os.ReadDir(filepath.Join(dataDir, "themes", archiveDirectory))
	require.NoError(t, err)
	require.Len(t, archives, 1)
	require.True(t, strings.HasPrefix(archives[0].Name(), "aurora-"))

	list := store.List()
	require.Len(t, list, 1)
	require.Equal(t, "Aurora", list[0].Name)
	require.NotEmpty(t, list[0].Checksum)

	// A restart rebuilds the same catalogue from disk.
	reopened, err := Open(Options{DataDir: dataDir, OnInstall: hooks.install, OnRemove: hooks.remove})
	require.NoError(t, err)
	require.Len(t, reopened.List(), 1)

	// Re-importing the same id upgrades it and keeps one archive.
	upgraded := themeEntries(map[string]any{"name": "Aurora Two"}, nil)
	_, err = reopened.Import(bytes.NewReader(zipFile(t, upgraded)), 0)
	require.NoError(t, err)
	catalog, ok := reopened.Catalog("aurora")
	require.True(t, ok)
	require.Equal(t, "Aurora Two", catalog.Name)
	archives, err = os.ReadDir(filepath.Join(dataDir, "themes", archiveDirectory))
	require.NoError(t, err)
	require.Len(t, archives, 1)

	require.NoError(t, reopened.Remove("aurora"))
	require.NoDirExists(t, root)
	require.Empty(t, reopened.List())
	require.Contains(t, hooks.removed, "aurora")
}

func TestStoreImportRejectsRootJSONAndMissingFiles(t *testing.T) {
	store, err := Open(Options{DataDir: t.TempDir()})
	require.NoError(t, err)

	withSecondJSON := themeEntries(nil, map[string]string{"extra.json": "{}"})
	_, err = store.Import(bytes.NewReader(zipFile(t, withSecondJSON)), 0)
	require.ErrorIs(t, err, ErrInvalidPackage)

	missingComponent := themeEntries(map[string]any{
		"components": []any{map[string]any{"id": "pricing", "name": "价格表", "file": "pricing.html"}},
	}, nil)
	_, err = store.Import(bytes.NewReader(zipFile(t, missingComponent)), 0)
	require.ErrorIs(t, err, ErrInvalidPackage)

	missingExtra := themeEntries(map[string]any{
		"pages": map[string]any{"extra": []any{
			map[string]any{"id": "archive", "path": "/articles", "file": "archive.html"},
		}},
	}, nil)
	_, err = store.Import(bytes.NewReader(zipFile(t, missingExtra)), 0)
	require.ErrorIs(t, err, ErrInvalidPackage)

	require.Empty(t, store.List())
}

func TestStoreImportRollsBackWhenBackendInstallFails(t *testing.T) {
	dataDir := t.TempDir()
	hooks := &recordingHooks{failNext: true}
	store, err := Open(Options{DataDir: dataDir, OnInstall: hooks.install})
	require.NoError(t, err)
	_, err = store.Import(bytes.NewReader(zipFile(t, themeEntries(nil, nil))), 0)
	require.ErrorIs(t, err, ErrInvalidPackage)
	require.NoDirExists(t, filepath.Join(dataDir, "themes", "aurora"))
	archives, err := os.ReadDir(filepath.Join(dataDir, "themes", archiveDirectory))
	require.NoError(t, err)
	require.Empty(t, archives)
}

func TestStoreWriteArchive(t *testing.T) {
	dataDir := t.TempDir()
	store, err := Open(Options{DataDir: dataDir})
	require.NoError(t, err)
	raw := zipFile(t, themeEntries(nil, nil))
	_, err = store.Import(bytes.NewReader(raw), 0)
	require.NoError(t, err)

	var buffer bytes.Buffer
	require.NoError(t, store.WriteArchive(&buffer, "aurora"))
	require.Equal(t, raw, buffer.Bytes())

	// A package dropped into the directory by hand has no stored upload; export
	// builds one from the extracted tree.
	manual := filepath.Join(dataDir, "themes", "manual")
	require.NoError(t, os.MkdirAll(filepath.Join(manual, "assets", "html"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(manual, ManifestFileName),
		minimalManifest(map[string]any{"id": "manual"}), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(manual, "assets", "html", "index.html"),
		[]byte("<html></html>"), 0o644))

	reopened, err := Open(Options{DataDir: dataDir})
	require.NoError(t, err)
	_, ok := reopened.Catalog("manual")
	require.True(t, ok)
	buffer.Reset()
	require.NoError(t, reopened.WriteArchive(&buffer, "manual"))
	names := map[string]bool{}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	require.NoError(t, err)
	for _, file := range reader.File {
		names[file.Name] = true
	}
	require.True(t, names[ManifestFileName])
	require.True(t, names["assets/html/index.html"])
}

func TestStoreResolveRefusesTraversal(t *testing.T) {
	store, err := Open(Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	_, err = store.Import(bytes.NewReader(zipFile(t, themeEntries(nil, nil))), 0)
	require.NoError(t, err)

	for _, path := range []string{"../theme.json", "assets/../../x", `assets\html\index.html`, "/etc/passwd"} {
		_, err := store.Resolve("aurora", path)
		require.Error(t, err, path)
	}
	path, err := store.Resolve("aurora", "assets/html/index.html")
	require.NoError(t, err)
	require.FileExists(t, path)
}
