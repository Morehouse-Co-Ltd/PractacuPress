package themes

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/practacu/practacu-press/internal/platform/safezip"
)

const (
	// archiveDirectory holds the original upload of every installed theme. The
	// directory is dot-prefixed so the catalogue scan skips it.
	archiveDirectory = ".archives"
	// stagingPrefix marks an in-progress import; scan skips it.
	stagingPrefix = ".incoming-"
	// backupPrefix marks the previous package of an in-progress upgrade.
	backupPrefix = ".replaced-"

	// DefaultMaxPackageBytes bounds one uploaded theme zip.
	DefaultMaxPackageBytes int64 = 32 << 20
	// DefaultMaxUnpackedBytes bounds the extracted tree.
	DefaultMaxUnpackedBytes int64 = 64 << 20
	// DefaultMaxFiles bounds the number of files in one package.
	DefaultMaxFiles = 500
)

// InstalledTheme is one package on disk. Root and Archive are server-only paths.
type InstalledTheme struct {
	Manifest     Manifest
	Root         string
	Archive      string
	Checksum     string
	InstalledAt  time.Time
	Capabilities Capabilities
	State        string
	LastError    string
}

// Catalog projects the installed package onto the API shape.
func (t InstalledTheme) Catalog() CatalogTheme {
	adminBase := ""
	if len(t.Manifest.AdminPages) > 0 {
		adminBase = "/themes/" + t.Manifest.ID + "/" + t.Manifest.Binding().AdminPage
	}
	return CatalogTheme{
		ID:            t.Manifest.ID,
		Name:          t.Manifest.Name,
		Description:   t.Manifest.Description,
		PrimaryColor:  t.Manifest.PrimaryColor,
		Version:       t.Manifest.Version,
		Author:        t.Manifest.Author,
		Homepage:      t.Manifest.Homepage,
		License:       t.Manifest.License,
		Schema:        t.Manifest.Schema,
		InstalledAt:   t.InstalledAt.UTC().Format(time.RFC3339),
		Checksum:      t.Checksum,
		Source:        "disk",
		State:         t.State,
		LastError:     t.LastError,
		Tokens:        t.Manifest.Tokens,
		Variant:       t.Manifest.Variant,
		Preview:       t.Manifest.Preview,
		Settings:      t.Manifest.Settings,
		Components:    t.Manifest.Components,
		AdminPages:    t.Manifest.AdminPages,
		Backend:       t.Manifest.Backend,
		Capabilities:  t.Capabilities,
		AdminPageBase: adminBase,
	}
}

// Options configures a Store. DataDir is the data root; packages live in
// <DataDir>/themes.
type Options struct {
	DataDir string
	Logger  *slog.Logger
	// MaxPackageBytes, MaxUnpackedBytes and MaxFiles override the defaults.
	MaxPackageBytes  int64
	MaxUnpackedBytes int64
	MaxFiles         int
	Now              func() time.Time
	// OnInstall runs after a package is renamed into place. Returning an error
	// rolls the import back (the previous package is restored).
	OnInstall func(InstalledTheme) error
	// OnRemove runs before a package directory is deleted, so the backend host
	// can unload the module while its files still exist.
	OnRemove func(id string)
}

// Store is the disk catalogue of installed theme packages.
type Store struct {
	root       string
	archiveDir string
	logger     *slog.Logger
	now        func() time.Time

	maxPackage  int64
	maxUnpacked int64
	maxFiles    int
	onInstall   func(InstalledTheme) error
	onRemove    func(string)

	mu     sync.RWMutex
	themes map[string]InstalledTheme
}

// Open scans the theme root and returns a ready catalogue.
func Open(options Options) (*Store, error) {
	dataDir := strings.TrimSpace(options.DataDir)
	if dataDir == "" {
		dataDir = "./data"
	}
	root := filepath.Join(dataDir, "themes")
	archiveDir := filepath.Join(root, archiveDirectory)
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return nil, fmt.Errorf("themes: create theme root: %w", err)
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	store := &Store{
		root:        root,
		archiveDir:  archiveDir,
		logger:      logger,
		now:         options.Now,
		maxPackage:  options.MaxPackageBytes,
		maxUnpacked: options.MaxUnpackedBytes,
		maxFiles:    options.MaxFiles,
		onInstall:   options.OnInstall,
		onRemove:    options.OnRemove,
		themes:      make(map[string]InstalledTheme),
	}
	if store.now == nil {
		store.now = func() time.Time { return time.Now().UTC() }
	}
	if store.maxPackage <= 0 {
		store.maxPackage = DefaultMaxPackageBytes
	}
	if store.maxUnpacked <= 0 {
		store.maxUnpacked = DefaultMaxUnpackedBytes
	}
	if store.maxFiles <= 0 {
		store.maxFiles = DefaultMaxFiles
	}
	if err := store.scan(); err != nil {
		return nil, err
	}
	return store, nil
}

// Root returns the theme package root.
func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

// List returns the catalogue sorted by name.
func (s *Store) List() []CatalogTheme {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]CatalogTheme, 0, len(s.themes))
	for _, theme := range s.themes {
		items = append(items, theme.Catalog())
	}
	sort.Slice(items, func(a, b int) bool {
		if items[a].Name != items[b].Name {
			return items[a].Name < items[b].Name
		}
		return items[a].ID < items[b].ID
	})
	return items
}

// Get returns one installed package, including its server-only paths.
func (s *Store) Get(id string) (InstalledTheme, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	theme, ok := s.themes[id]
	return theme, ok
}

// Catalog returns one catalogue entry.
func (s *Store) Catalog(id string) (CatalogTheme, bool) {
	theme, ok := s.Get(id)
	if !ok {
		return CatalogTheme{}, false
	}
	return theme.Catalog(), true
}

// Import installs one zip package. Re-importing the same id upgrades it.
func (s *Store) Import(reader io.Reader, maxBytes int64) (CatalogTheme, error) {
	if maxBytes <= 0 {
		maxBytes = s.maxPackage
	}
	data, err := safezip.Read(reader, maxBytes)
	if err != nil {
		if errors.Is(err, safezip.ErrTooLarge) {
			return CatalogTheme{}, fmt.Errorf("%w: %v", ErrPackageTooLarge, err)
		}
		return CatalogTheme{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return CatalogTheme{}, fmt.Errorf("%w: not a zip archive: %v", ErrInvalidPackage, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	staging, err := os.MkdirTemp(s.root, stagingPrefix+"*")
	if err != nil {
		return CatalogTheme{}, fmt.Errorf("themes: create staging directory: %w", err)
	}
	staged := true
	defer func() {
		if staged {
			_ = os.RemoveAll(staging)
		}
	}()

	if _, err := safezip.Extract(archive, staging, safezip.Limits{
		MaxFiles:    s.maxFiles,
		MaxUnpacked: s.maxUnpacked,
	}); err != nil {
		if errors.Is(err, safezip.ErrTooLarge) {
			return CatalogTheme{}, fmt.Errorf("%w: %v", ErrPackageTooLarge, err)
		}
		return CatalogTheme{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}

	manifest, capabilities, err := loadPackageTree(staging)
	if err != nil {
		return CatalogTheme{}, err
	}

	sum := sha256.Sum256(data)
	checksum := "sha256:" + hex.EncodeToString(sum[:])
	archivePath := filepath.Join(s.archiveDir, manifest.ID+"-"+hex.EncodeToString(sum[:])+".zip")
	if err := writeArchive(data, archivePath); err != nil {
		return CatalogTheme{}, err
	}
	removeFailed := true
	defer func() {
		if removeFailed {
			_ = os.Remove(archivePath)
		}
	}()

	destination, err := s.packageDir(manifest.ID)
	if err != nil {
		return CatalogTheme{}, err
	}
	backup, err := s.moveAside(destination)
	if err != nil {
		return CatalogTheme{}, err
	}
	restore := func() {
		_ = os.RemoveAll(destination)
		if backup == "" {
			return
		}
		if err := os.Rename(backup, destination); err != nil {
			s.logger.Error("restoring the previous theme package failed", "theme", manifest.ID, "error", err)
		}
	}
	if err := os.Rename(staging, destination); err != nil {
		restore()
		return CatalogTheme{}, fmt.Errorf("themes: move package into place: %w", err)
	}
	staged = false

	installed := InstalledTheme{
		Manifest:     manifest,
		Root:         destination,
		Archive:      archivePath,
		Checksum:     checksum,
		InstalledAt:  s.now(),
		Capabilities: capabilities,
		State:        "installed",
	}
	if s.onInstall != nil {
		if err := s.onInstall(installed); err != nil {
			removeFailed = false
			_ = os.Remove(archivePath)
			restore()
			return CatalogTheme{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
		}
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	s.removeArchivesLocked(manifest.ID, archivePath)
	s.themes[manifest.ID] = installed
	removeFailed = false
	return installed.Catalog(), nil
}

// Remove deletes one package and its archive. The caller must have checked that
// no site is using it.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	theme, ok := s.themes[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if s.onRemove != nil {
		s.onRemove(id)
	}
	dir, err := s.packageDir(id)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("themes: delete package %s: %w", id, err)
	}
	s.removeArchivesLocked(id, "")
	if theme.Archive != "" {
		_ = os.Remove(theme.Archive)
	}
	delete(s.themes, id)
	return nil
}

// WriteArchive streams the original zip of one theme, or a freshly built zip
// when the package was dropped into the directory by hand.
func (s *Store) WriteArchive(w io.Writer, id string) error {
	theme, ok := s.Get(id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if theme.Archive != "" {
		file, err := os.Open(theme.Archive)
		if err == nil {
			defer file.Close()
			if _, err := io.Copy(w, file); err == nil {
				return nil
			}
		}
	}
	return writePackageZip(w, theme.Root)
}

// Resolve maps a package-relative path to an absolute path inside the package.
// The path is untrusted (it may come from a URL), so traversal is rejected here.
func (s *Store) Resolve(id, relative string) (string, error) {
	theme, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return resolveInside(theme.Root, relative)
}

// ReadFile reads one bounded file of a package.
func (s *Store) ReadFile(id, relative string) ([]byte, error) {
	path, err := s.Resolve(id, relative)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, relative)
	}
	if info.Size() > MaxPageBytes {
		return nil, fmt.Errorf("%w: %s is too large", ErrPackageTooLarge, relative)
	}
	return os.ReadFile(path)
}

// PageSource reads a page file of one theme.
func (s *Store) PageSource(id, relative string) ([]byte, error) {
	return s.ReadFile(id, relative)
}

// --- scanning --------------------------------------------------------------

func (s *Store) scan() error {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return fmt.Errorf("themes: read theme root: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(s.root, entry.Name())
		manifest, capabilities, err := loadPackageTree(dir)
		if err != nil {
			// One broken directory must not stop the process from booting. The
			// operator sees the log line; re-importing fixes it.
			s.logger.Warn("skipping unreadable theme package", "dir", entry.Name(), "error", err)
			continue
		}
		installedAt := entryTime(dir)
		archive, checksum := latestArchive(s.archiveDir, manifest.ID)
		theme := InstalledTheme{
			Manifest:     manifest,
			Root:         dir,
			Archive:      archive,
			Checksum:     checksum,
			InstalledAt:  installedAt,
			Capabilities: capabilities,
			State:        "installed",
		}
		if s.onInstall != nil {
			if err := s.onInstall(theme); err != nil {
				s.logger.Warn("theme backend could not be loaded", "theme", manifest.ID, "error", err)
				theme.State = "failed"
				theme.LastError = "backend: " + err.Error()
			}
		}
		s.themes[manifest.ID] = theme
	}
	return nil
}

// loadPackageTree reads and validates the package at dir.
func loadPackageTree(dir string) (Manifest, Capabilities, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Manifest{}, Capabilities{}, fmt.Errorf("%w: read package: %v", ErrInvalidPackage, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if strings.HasSuffix(name, ".json") && entry.Name() != ManifestFileName {
			return Manifest{}, Capabilities{}, fmt.Errorf(
				"%w: the package root may only contain %s, found %q", ErrInvalidPackage, ManifestFileName, entry.Name())
		}
	}
	manifestPath := filepath.Join(dir, ManifestFileName)
	info, err := os.Stat(manifestPath)
	if err != nil || !info.Mode().IsRegular() {
		return Manifest{}, Capabilities{}, fmt.Errorf(
			"%w: the package root must contain %s", ErrInvalidPackage, ManifestFileName)
	}
	if info.Size() > MaxManifestBytes {
		return Manifest{}, Capabilities{}, fmt.Errorf("%w: %s exceeds %d bytes", ErrPackageTooLarge, ManifestFileName, MaxManifestBytes)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return Manifest{}, Capabilities{}, fmt.Errorf("%w: read %s: %v", ErrInvalidPackage, ManifestFileName, err)
	}
	manifest, err := ParseManifest(raw)
	if err != nil {
		return Manifest{}, Capabilities{}, err
	}
	capabilities, err := detectCapabilities(dir, manifest)
	if err != nil {
		return Manifest{}, Capabilities{}, err
	}
	return manifest, capabilities, nil
}

// detectCapabilities checks the files a manifest references and derives what the
// package can render. A missing optional page disables that capability; a
// missing explicitly declared component, admin page, extra page or backend is an
// import error.
func detectCapabilities(root string, manifest Manifest) (Capabilities, error) {
	folders := manifest.Binding()
	pages := manifest.PageBindings()
	var capabilities Capabilities

	if path, err := resolveInside(root, path.Join(folders.HTML, pages.Home)); err == nil {
		if regularSize(path, MaxPageBytes) {
			capabilities.Home = true
		}
	}
	if path, err := resolveInside(root, path.Join(folders.HTML, pages.Article)); err == nil {
		if regularSize(path, MaxPageBytes) {
			capabilities.Article = true
		}
	}
	if path, err := resolveInside(root, path.Join(folders.HTML, pages.ArticleEdit)); err == nil {
		if regularSize(path, MaxPageBytes) {
			capabilities.ArticleEdit = true
		}
	}

	pageDir, err := resolveInside(root, path.Join(folders.HTML, pages.Page))
	if err == nil {
		if entries, readErr := os.ReadDir(pageDir); readErr == nil {
			for _, entry := range entries {
				if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".html") {
					continue
				}
				if len(capabilities.PageTemplates) >= MaxPageTemplates {
					break
				}
				id := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
				if !themeIDPattern.MatchString(id) {
					continue
				}
				capabilities.PageTemplates = append(capabilities.PageTemplates, id)
			}
			sort.Strings(capabilities.PageTemplates)
		}
	}

	for index, extra := range pages.Extra {
		relative := path.Join(folders.HTML, extra.File)
		if extra.Dir != "" {
			relative = path.Join(folders.HTML, extra.Dir)
		}
		path, resolveErr := resolveInside(root, relative)
		if resolveErr != nil {
			return Capabilities{}, fmt.Errorf("%w: pages.extra[%d]: %v", ErrInvalidPackage, index, resolveErr)
		}
		info, statErr := os.Stat(path)
		if statErr != nil {
			return Capabilities{}, fmt.Errorf("%w: pages.extra[%d] references %s, which is missing", ErrInvalidPackage, index, relative)
		}
		if extra.Dir == "" {
			if !info.Mode().IsRegular() || info.Size() > MaxPageBytes {
				return Capabilities{}, fmt.Errorf("%w: pages.extra[%d] references an invalid file", ErrInvalidPackage, index)
			}
		} else if !info.IsDir() {
			return Capabilities{}, fmt.Errorf("%w: pages.extra[%d] references a file, not a directory", ErrInvalidPackage, index)
		}
		capabilities.ExtraPages = append(capabilities.ExtraPages, extra)
	}

	componentDir, err := resolveInside(root, folders.Component)
	if err == nil {
		if _, statErr := os.Stat(componentDir); statErr == nil {
			for index, component := range manifest.Components {
				path, resolveErr := resolveInside(componentDir, component.File)
				if resolveErr != nil {
					return Capabilities{}, fmt.Errorf("%w: components[%d]: %v", ErrInvalidPackage, index, resolveErr)
				}
				if !regularSize(path, MaxComponentBytes) {
					return Capabilities{}, fmt.Errorf("%w: components[%d] references %s, which is missing or too large",
						ErrInvalidPackage, index, component.File)
				}
			}
			capabilities.Components = len(manifest.Components) > 0
		} else if len(manifest.Components) > 0 {
			return Capabilities{}, fmt.Errorf("%w: folders.component %s is missing", ErrInvalidPackage, folders.Component)
		}
	} else if len(manifest.Components) > 0 {
		return Capabilities{}, fmt.Errorf("%w: folders.component %s is invalid", ErrInvalidPackage, folders.Component)
	}

	adminDir, err := resolveInside(root, folders.AdminPage)
	if err == nil {
		if _, statErr := os.Stat(adminDir); statErr == nil {
			for index, page := range manifest.AdminPages {
				path, resolveErr := resolveInside(adminDir, page.File)
				if resolveErr != nil {
					return Capabilities{}, fmt.Errorf("%w: admin_pages[%d]: %v", ErrInvalidPackage, index, resolveErr)
				}
				if !regularSize(path, MaxAdminPageBytes) {
					return Capabilities{}, fmt.Errorf("%w: admin_pages[%d] references %s, which is missing or too large",
						ErrInvalidPackage, index, page.File)
				}
			}
			capabilities.AdminPages = len(manifest.AdminPages) > 0
		} else if len(manifest.AdminPages) > 0 {
			return Capabilities{}, fmt.Errorf("%w: folders.admin_page %s is missing", ErrInvalidPackage, folders.AdminPage)
		}
	} else if len(manifest.AdminPages) > 0 {
		return Capabilities{}, fmt.Errorf("%w: folders.admin_page %s is invalid", ErrInvalidPackage, folders.AdminPage)
	}

	if manifest.Backend != nil {
		goDir, resolveErr := resolveInside(root, folders.Go)
		if resolveErr != nil {
			return Capabilities{}, fmt.Errorf("%w: folders.go %s is invalid", ErrInvalidPackage, folders.Go)
		}
		path, resolveErr := resolveInside(goDir, manifest.Backend.Entry)
		if resolveErr != nil {
			return Capabilities{}, fmt.Errorf("%w: backend.entry: %v", ErrInvalidPackage, resolveErr)
		}
		if !regularSize(path, MaxWasmBytes) {
			return Capabilities{}, fmt.Errorf("%w: backend.entry %s is missing or too large", ErrInvalidPackage, manifest.Backend.Entry)
		}
		capabilities.Backend = true
	}
	return capabilities, nil
}

// --- helpers ---------------------------------------------------------------

func (s *Store) packageDir(id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.HasPrefix(id, ".") ||
		strings.ContainsAny(id, `/\:`) || !themeIDPattern.MatchString(id) {
		return "", fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	dir := filepath.Join(s.root, id)
	if err := ensureInside(s.root, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// moveAside renames an existing package directory to a dot-prefixed backup.
func (s *Store) moveAside(destination string) (string, error) {
	if _, err := os.Stat(destination); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("themes: inspect package directory: %w", err)
	}
	backup, err := os.MkdirTemp(s.root, backupPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("themes: prepare package replacement: %w", err)
	}
	if err := os.Remove(backup); err != nil {
		return "", fmt.Errorf("themes: prepare package replacement: %w", err)
	}
	if err := os.Rename(destination, backup); err != nil {
		return "", fmt.Errorf("themes: set previous package aside: %w", err)
	}
	return backup, nil
}

// removeArchivesLocked keeps exactly the archive named keep, removing stale
// uploads of the same id.
func (s *Store) removeArchivesLocked(id, keep string) {
	entries, err := os.ReadDir(s.archiveDir)
	if err != nil {
		return
	}
	prefix := id + "-"
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) ||
			!strings.HasSuffix(strings.ToLower(entry.Name()), ".zip") {
			continue
		}
		path := filepath.Join(s.archiveDir, entry.Name())
		if keep != "" && filepath.Clean(path) == filepath.Clean(keep) {
			continue
		}
		_ = os.Remove(path)
	}
}

// latestArchive finds the newest stored upload for an id and reports its
// checksum (the file name carries the full plain SHA-256).
func latestArchive(dir, id string) (string, string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}
	prefix := id + "-"
	var newest string
	var newestTime time.Time
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(strings.ToLower(name), ".zip") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if newest == "" || info.ModTime().After(newestTime) {
			newest = filepath.Join(dir, name)
			newestTime = info.ModTime()
		}
	}
	if newest == "" {
		return "", ""
	}
	hash := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(newest), prefix), ".zip")
	return newest, "sha256:" + hash
}

func writeArchive(data []byte, path string) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".archive-*")
	if err != nil {
		return fmt.Errorf("themes: store archive: %w", err)
	}
	temp := file.Name()
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(temp)
		return fmt.Errorf("themes: store archive: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("themes: store archive: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("themes: store archive: %w", err)
	}
	return nil
}

// writePackageZip builds a deterministic-ish zip from an extracted package. It
// is the export fallback for a package dropped into the directory by hand.
func writePackageZip(w io.Writer, root string) error {
	writer := zip.NewWriter(w)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = name
		header.Method = zip.Deflate
		file, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		defer source.Close()
		_, err = io.Copy(file, source)
		return err
	})
	if err != nil {
		_ = writer.Close()
		return fmt.Errorf("themes: build archive: %w", err)
	}
	return writer.Close()
}

// resolveInside joins relative to root and refuses anything outside root.
func resolveInside(root, relative string) (string, error) {
	relative = strings.TrimSpace(relative)
	if relative == "" {
		return "", errors.New("themes: empty package path")
	}
	if strings.ContainsRune(relative, 0) || strings.ContainsRune(relative, ':') ||
		strings.Contains(relative, `\`) || strings.HasPrefix(relative, "/") {
		return "", fmt.Errorf("themes: invalid package path %q", relative)
	}
	clean := cleanRelative(relative)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("themes: package path escapes the package: %q", relative)
	}
	target := filepath.Join(root, filepath.FromSlash(clean))
	if err := ensureInside(root, target); err != nil {
		return "", err
	}
	return target, nil
}

func ensureInside(root, target string) error {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("themes: resolve package root: %w", err)
	}
	absoluteTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("themes: resolve package path: %w", err)
	}
	rel, err := filepath.Rel(absoluteRoot, absoluteTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("themes: path escapes the theme root")
	}
	return nil
}

func regularSize(path string, max int64) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() <= max
}

func entryTime(dir string) time.Time {
	info, err := os.Stat(dir)
	if err != nil {
		return time.Now().UTC()
	}
	return info.ModTime().UTC()
}
